package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/scene"
)

type assetSpec struct {
	spriteSpec `yaml:",inline"`
	Path       string   `yaml:"path"`
	Face       int      `yaml:"face_index"`
	Fallback   []string `yaml:"fallback"`
}

var importLock sync.Mutex

type resourceRecord struct {
	info        os.FileInfo
	hash        string
	model       *scene.ModelAsset
	cachedModel os.FileInfo
}

func sameResourceFile(a, b os.FileInfo) bool {
	if !os.SameFile(a, b) || a.Size() != b.Size() || !a.ModTime().Equal(b.ModTime()) {
		return false
	}
	x, ok := a.Sys().(*syscall.Stat_t)
	y, other := b.Sys().(*syscall.Stat_t)
	return ok && other && x.Ctim == y.Ctim
}

// The current revision stays pinned even after its source file is replaced.
// Retain recently opened drafts and the previous renderer across handoff.
func (g *gateway) sweepResources() {
	if time.Since(g.resourceSweep) < time.Hour {
		return
	}
	g.resourceSweep = time.Now()
	keep := map[string]bool{}
	g.mu.Lock()
	if g.project.Scene != nil {
		for _, a := range g.project.Scene.Resources {
			keep[a.Hash] = true
		}
	}
	g.mu.Unlock()
	dir := g.resourceDir()
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if keep[f.Name()] || !versionName.MatchString(f.Name()) || !f.Type().IsRegular() {
			continue
		}
		if info, e := f.Info(); e == nil && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

var versionName = regexp.MustCompile("^[a-f0-9]{64}$")

func (g *gateway) resourceDir() string {
	dir, _ := filepath.Abs(filepath.Join(g.data, "resource-cache"))
	return dir
}

// Older layout.json files kept the SVG cache key and movie size but omitted
// frame/layer counts and the opacity table size. Re-read only the pinned SVG1
// header before rebuilding the scene. A replaced source must not change a
// saved revision. WebP atlases carry their timing in the MOT1 payload.
func (g *gateway) restoreSVGAnimations(assets map[string]scene.Asset) {
	for id, a := range assets {
		if !a.Vector || a.Movie <= 0 || (a.Frames > 0 && a.Layers > 0) {
			continue
		}
		if !versionName.MatchString(a.Hash) {
			log.Printf("资源 %s 的 SVG 缓存标识无效", id)
			continue
		}
		header := scene.Asset{}
		if err := imageInfo(filepath.Join(g.resourceDir(), a.Hash), &header, a.Movie); err != nil {
			log.Printf("资源 %s 无法恢复 SVG 动画信息: %v", id, err)
			continue
		}
		if !header.Vector || header.Layers == 0 || header.Width != a.Width || header.Height != a.Height {
			log.Printf("资源 %s 的 SVG 动画缓存与已保存的布局不匹配", id)
			continue
		}
		a.Frames, a.Layers, a.AlphaBytes = header.Frames, header.Layers, header.AlphaBytes
		assets[id] = a
	}
}

func inspectSVG(data []byte) (bool, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	animated := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return animated, nil
		}
		if err != nil {
			return false, err
		}
		switch t := tok.(type) {
		case xml.Directive:
			return false, fmt.Errorf("SVG 不支持外部声明")
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "script", "foreignobject", "animatemotion", "set":
				return false, fmt.Errorf("SVG 不支持 %s", t.Name.Local)
			case "animate", "animatetransform":
				if t.Name.Local != "animate" && t.Name.Local != "animateTransform" {
					return false, fmt.Errorf("SVG 动画标签大小写无效")
				}
				animated = true
			}
			for _, a := range t.Attr {
				if a.Name.Local == "href" {
					if t.Name.Local == "animate" || t.Name.Local == "animateTransform" {
						return false, fmt.Errorf("SVG 动画仅支持直接作用于父元素")
					}
					if !strings.HasPrefix(strings.TrimSpace(a.Value), "#") {
						return false, fmt.Errorf("不支持外部图片引用")
					}
				}
			}
		}
	}
}
func (g *gateway) importResources(src string) (map[string]scene.Asset, error) {
	if strings.TrimSpace(src) == "" {
		return nil, nil
	}
	var doc struct {
		Resources map[string]assetSpec `yaml:"resources"`
	}
	d := yaml.NewDecoder(strings.NewReader(src))
	d.KnownFields(true)
	if err := d.Decode(&doc); err != nil {
		return nil, fmt.Errorf("全局资源: %w", err)
	}
	if doc.Resources == nil || len(doc.Resources) > 256 || d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("需要单份 resources 映射，最多 256 项")
	}
	if len(doc.Resources) == 0 {
		return nil, nil
	}
	if g.assetRoot == nil {
		return nil, fmt.Errorf("资源目录不可用")
	}
	importLock.Lock()
	defer importLock.Unlock()
	if err := os.MkdirAll(g.resourceDir(), 0700); err != nil {
		return nil, err
	}
	g.sweepResources()
	out := map[string]scene.Asset{}
	var total int64
	for id, s := range doc.Resources {
		if !csslv.AssetID.MatchString(id) || id == "none" || !fs.ValidPath(s.Path) || s.Path == "." || strings.ContainsAny(s.Path, "\\:\x00") || s.Face < 0 || s.Face > 65535 {
			return nil, fmt.Errorf("%s 资源 ID、路径或字体索引无效", id)
		}
		a, n, err := g.importOne(s)
		if err != nil {
			return nil, fmt.Errorf("资源 %s: %w", id, err)
		}
		if a.Kind == "image" {
			err = imageInfo(filepath.Join(g.resourceDir(), a.Hash), &a, n)
			if err != nil {
				return nil, fmt.Errorf("资源 %s: %w", id, err)
			}
		}
		total += n
		if total > 256<<20 {
			return nil, fmt.Errorf("规范化资源合计超过 256 MiB")
		}
		out[id] = a
	}
	for id, a := range out {
		if len(a.Fallback) > 4 {
			return nil, fmt.Errorf("%s 最多四个回退字体", id)
		}
		for i, k := range a.Fallback {
			if k == id || out[k].Kind != "font" || slices.Contains(a.Fallback[:i], k) || len(out[k].Fallback) > 0 {
				return nil, fmt.Errorf("%s 回退须为不重复的独立字体 ID，不能嵌套或成环", id)
			}
		}
	}
	return out, nil
}

func (g *gateway) resourceFileError(path string, info fs.FileInfo, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if alt, ok := strings.CutPrefix(path, "assets/"); ok {
			if file, e := g.assetRoot.Stat(alt); e == nil && file.Mode().IsRegular() {
				return fmt.Errorf("文件不存在 %q，请改用 %q", path, alt)
			}
		}
		return fmt.Errorf("文件不存在 %q，请检查相对于资源目录的路径和大小写", path)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("服务账号无权读取 %q，请检查文件和上级目录权限", path)
	case err != nil:
		return fmt.Errorf("无法访问 %q，%w", path, err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%q 不是普通文件", path)
	case info.Size() == 0:
		return fmt.Errorf("%q 是空文件", path)
	case info.Size() > 64<<20:
		return fmt.Errorf("%q 超过 64 MiB（%d 字节）", path, info.Size())
	}
	return nil
}

func (g *gateway) importOne(s assetSpec) (a scene.Asset, n int64, err error) {
	format := strings.ToLower(strings.TrimPrefix(filepath.Ext(s.Path), "."))
	a.Kind = "image"
	switch format {
	case "hmi3d":
		a.Kind = "model_3d"
		if s.Face != 0 || len(s.Fallback) > 0 || s.spriteSpec != (spriteSpec{}) {
			return a, 0, fmt.Errorf("三维模型仅支持 path 参数")
		}
	case "otf", "ttf", "otc", "ttc", "woff", "woff2":
		a.Kind = "font"
		a.Fallback = s.Fallback
		format = "font"
	case "jpg":
		format = "jpeg"
	case "svg", "webp", "jpeg", "png", "gif":
	default:
		return a, 0, fmt.Errorf("不支持 %s，仅支持字体、JPG/PNG/SVG/WebP/GIF 及 HMI3D 模型", format)
	}
	if e := s.sprite(format); e != nil {
		return a, 0, e
	}
	if a.Kind == "image" && (s.Face != 0 || len(s.Fallback) > 0) {
		return a, 0, fmt.Errorf("图片参数无效或为精灵图")
	}
	stat, err := g.assetRoot.Stat(s.Path)
	if err = g.resourceFileError(s.Path, stat, err); err != nil {
		return a, 0, err
	}
	f, err := g.assetRoot.Open(s.Path)
	if err != nil {
		return a, 0, g.resourceFileError(s.Path, nil, err)
	}
	defer f.Close()
	stat, err = f.Stat()
	if err = g.resourceFileError(s.Path, stat, err); err != nil {
		return a, 0, err
	}
	key := fmt.Sprintf("%d/%s/%v", s.Face, s.Path, s.spriteSpec)
	if old, ok := g.resourceIndex[key]; ok && sameResourceFile(stat, old.info) {
		if cached, e := os.Stat(filepath.Join(g.resourceDir(), old.hash)); e == nil &&
			(format != "hmi3d" || old.cachedModel != nil && sameResourceFile(cached, old.cachedModel)) {
			a.Hash = old.hash
			a.Model = old.model
			return a, cached.Size(), nil
		}
	}
	defer func() {
		if err == nil && a.Hash != "" {
			if g.resourceIndex == nil || len(g.resourceIndex) >= 512 {
				g.resourceIndex = map[string]resourceRecord{}
			}
			rec := resourceRecord{info: stat, hash: a.Hash, model: a.Model}
			if a.Model != nil {
				rec.cachedModel, _ = os.Stat(filepath.Join(g.resourceDir(), a.Hash))
			}
			g.resourceIndex[key] = rec
		}
	}()
	h := sha256.New()
	version := "v2"
	if format == "svg" {
		version = "vector1"
	}
	prefix := fmt.Sprintf("%s/%s/%d/%v/", version, format, s.Face, s.spriteSpec)
	io.WriteString(h, prefix)
	if got, e := io.Copy(h, io.LimitReader(f, 64<<20+1)); e != nil || got != stat.Size() {
		return a, 0, fmt.Errorf("文件读取不完整")
	}
	a.Hash = fmt.Sprintf("%x", h.Sum(nil))
	dest := filepath.Join(g.resourceDir(), a.Hash)
	// A cold HMI3D import also needs the validated view and device IDs. Read
	// its source once more below and commit those exact bytes to the cache.
	if format != "hmi3d" {
		if st, e := os.Stat(dest); e == nil {
			return a, st.Size(), nil
		}
	}
	if _, err = f.Seek(0, 0); err != nil {
		return a, 0, err
	}
	// Snapshot the validated bytes before invoking the isolated converter.
	data, err := io.ReadAll(io.LimitReader(f, 64<<20+1))
	if err != nil {
		return a, 0, err
	}
	h.Reset()
	io.WriteString(h, prefix)
	h.Write(data)
	if fmt.Sprintf("%x", h.Sum(nil)) != a.Hash {
		return a, 0, fmt.Errorf("文件正在变化，请重试")
	}
	var animatedSVG bool
	if format == "svg" {
		if animatedSVG, err = inspectSVG(data); err != nil {
			return a, 0, err
		}
	}
	tmp, err := os.CreateTemp(g.resourceDir(), ".import-*")
	if err != nil {
		return a, 0, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	path := importerPath()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	convert := func(raw []byte, out io.Writer) error {
		mode := format
		if mode == "svg" {
			mode = "svg-geometry"
		}
		cmd := exec.CommandContext(ctx, path, mode, strconv.Itoa(s.Face))
		cmd.Stdin = bytes.NewReader(raw)
		cmd.Stdout = out
		return cmd.Run()
	}
	switch {
	case format == "hmi3d":
		if a.Model, err = inspectModel(data); err == nil {
			_, err = tmp.Write(data)
		}
	case format == "gif":
		err = gifMovie(tmp, data)
	case animatedSVG:
		err = svgMovie(tmp, data, convert)
	case format == "svg":
		var info bytes.Buffer
		cmd := exec.CommandContext(ctx, path, "svg-info", "0")
		cmd.Stdin, cmd.Stdout = bytes.NewReader(data), &info
		if err = cmd.Run(); err == nil && info.Len() == 8 {
			header := [8]uint32{vectorMagic, binary.LittleEndian.Uint32(info.Bytes()), binary.LittleEndian.Uint32(info.Bytes()[4:])}
			if err = binary.Write(tmp, binary.LittleEndian, header); err == nil {
				_, err = tmp.Write(data)
			}
		}
	default:
		err = convert(data, tmp)
		if err == nil && s.Type == "sprite" {
			err = s.atlas(tmp)
		}
	}
	if err != nil {
		return a, 0, fmt.Errorf("%s 解码失败 (%w)", format, err)
	}
	n, err = tmp.Seek(0, io.SeekEnd)
	if err != nil || n < 8 || n > 64<<20 {
		return a, 0, fmt.Errorf("资源尺寸异常")
	}
	if a.Kind == "image" {
		head := make([]byte, 8)
		if _, err = tmp.ReadAt(head, 0); err != nil {
			return a, 0, err
		}
		if _, _, ok := imageSize(head, n); !ok && binary.LittleEndian.Uint32(head) != movieMagic && binary.LittleEndian.Uint32(head) != vectorMagic {
			return a, 0, fmt.Errorf("像素数据不完整")
		}
	}
	if err = tmp.Close(); err != nil {
		return a, 0, err
	}
	return a, n, os.Rename(tmp.Name(), dest)
}
func imageSize(b []byte, n int64) (int, int, bool) {
	if len(b) < 8 {
		return 0, 0, false
	}
	w, h := int(binary.LittleEndian.Uint32(b)), int(binary.LittleEndian.Uint32(b[4:]))
	return w, h, w > 0 && h > 0 && w <= 8192 && h <= 8192 && int64(w*h*4+8) == n
}
func (g *gateway) resourcePreview(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("version")
	if !versionName.MatchString(key) {
		http.NotFound(w, r)
		return
	}
	p := filepath.Join(g.resourceDir(), key)
	data, err := os.ReadFile(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(data) >= 32 && binary.LittleEndian.Uint32(data) == vectorMagic {
		previewVector(w, r, data)
		return
	}
	if modelMagic(data) || len(data) >= 32 && binary.LittleEndian.Uint32(data) == movieMagic {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(data)
	} else if x, y, ok := imageSize(data, int64(len(data))); ok {
		writePreviewPNG(w, data[8:], x, y)
	} else {
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(data)
	}
}
