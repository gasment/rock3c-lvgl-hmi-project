// panel-link decodes local WebSocket frames outside the graphics process.
// stdout carries little-endian records, never logs.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
)

type frame struct {
	ListRevision              uint32 `json:"list_revision"`
	RefreshBackdrop           bool   `json:"refresh_backdrop"`
	Scene                     *scene.Program
	Op                        string
	Seq, Revision, Generation uint64
	Routes                    map[uint32]binding.Anchor
	Values                    map[uint32]any
	Errors                    map[uint32]string
	ComputedErrors            map[string]string `json:"computed_errors"`
	At                        int64             `json:"at_us"`
	Eval                      int64             `json:"eval_us"`
}

func statusRoutes() map[binding.Anchor]uint32 {
	r := map[binding.Anchor]uint32{}
	for i := range 64 {
		if i == 30 || i == 31 {
			continue
		}
		r[binding.Anchor{Page: "status", Widget: fmt.Sprintf("metric%d", i), Property: "value"}] = uint32(i)
	}
	for i, k := range []string{"text", "text_color"} {
		r[binding.Anchor{Page: "status", Widget: "summary", Property: k}] = uint32(64 + i)
	}
	return r
}
func encode(f frame, routes map[uint32]uint32) ([]byte, error) {
	var b bytes.Buffer
	put := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	put(uint32(len(f.Values)))
	put(f.At)
	put(f.Eval)
	for id, v := range f.Values {
		slot, ok := routes[id]
		if !ok {
			return nil, errors.New("unknown anchor")
		}
		put(slot)
		if slot == 64 {
			s, ok := v.(string)
			if !ok || len(s) > 4096 {
				return nil, errors.New("invalid text")
			}
			put(uint32(len(s)))
			b.WriteString(s)
		} else {
			n, ok := v.(float64)
			if !ok || n < 0 || n > 0xffffff || float64(uint32(n)) != n || slot < 64 && n > 999 {
				return nil, errors.New("invalid value")
			}
			put(uint32(n))
		}
	}
	return b.Bytes(), nil
}

type nativePipe struct {
	page   string
	blob   []byte
	routes map[uint32]uint32
}

// Keep the transport bound independent of the number of routes. Native
// scene_receive applies the same bound to the decoded strings in a batch.
const maxFrameBytes = 24 << 20

func (p *nativePipe) encode(f frame) ([]byte, error) {
	var b bytes.Buffer
	put := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	routes, blob := p.routes, p.blob
	if f.Scene != nil {
		if f.Scene.Page != p.page || len(f.Scene.Blob) < 8 || len(f.Scene.Blob) > scene.MaxSceneBytes || len(f.Scene.IDs) > scene.MaxDynamicRoutes {
			return nil, errors.New("invalid scene")
		}
		if blob == nil {
			blob = f.Scene.Blob
			b.Write(blob)
		} else if !bytes.Equal(blob, f.Scene.Blob) {
			return nil, errors.New("scene changed without restart")
		}
		routes = make(map[uint32]uint32, len(f.Scene.IDs))
		for i, id := range f.Scene.IDs {
			if _, ok := f.Routes[id]; !ok {
				return nil, errors.New("missing scene anchor")
			}
			if _, ok := routes[id]; ok {
				return nil, errors.New("duplicate scene anchor")
			}
			routes[id] = uint32(i)
		}
	}
	if routes == nil || f.Op == "snapshot" && len(f.Values) != len(routes) {
		return nil, errors.New("incomplete native snapshot")
	}
	count := uint32(len(f.Values))
	if f.ListRevision != 0 {
		count |= 1 << 30
	}
	if f.RefreshBackdrop {
		count |= 1 << 31
	}
	put(count)
	put(f.At)
	put(f.Eval)
	if f.ListRevision != 0 {
		put(f.ListRevision)
	}
	remaining := maxFrameBytes
	for id, v := range f.Values {
		slot, ok := routes[id]
		if !ok {
			return nil, errors.New("unknown scene route")
		}
		put(slot)
		switch x := v.(type) {
		case string:
			remaining -= len(x)
			if len(x) > 4096 || remaining < 0 {
				return nil, errors.New("text too long")
			}
			put(uint32(len(x) + 1))
			b.WriteString(x)
		case float64:
			if float64(int32(x)) != x {
				return nil, errors.New("invalid native integer")
			}
			put(uint32(0))
			put(int32(x))
		case bool:
			put(uint32(0))
			if x {
				put(uint32(1))
			} else {
				put(uint32(0))
			}
		case nil:
			put(^uint32(0))
		default:
			return nil, errors.New("unsupported native value")
		}
	}
	p.routes, p.blob = routes, blob
	return b.Bytes(), nil
}
func stream(port int, key string, rev, gen uint64, builtin bool, pipe *nativePipe) error {
	ws, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d/api/panel/bindings", port), http.Header{"X-Hmi-Display-Key": {key}})
	if err != nil {
		return err
	}
	defer ws.Close()
	ws.SetReadLimit(maxFrameBytes)
	page := "status"
	if pipe.page != "" {
		page = pipe.page
	}
	if err := ws.WriteJSON(map[string]any{"op": "subscribe", "revision": rev, "generation": gen, "pages": []string{page}, "builtin": builtin, "native": pipe.page != ""}); err != nil {
		return err
	}
	var seq uint64
	routes := map[uint32]uint32{}
	expected := statusRoutes()
	ws.SetPingHandler(func(s string) error {
		ws.SetReadDeadline(time.Now().Add(30 * time.Second))
		return ws.WriteControl(websocket.PongMessage, []byte(s), time.Now().Add(time.Second))
	})
	for {
		ws.SetReadDeadline(time.Now().Add(30 * time.Second))
		_, raw, err := ws.ReadMessage()
		if err != nil {
			return err
		}
		var f frame
		if err = json.Unmarshal(raw, &f); err != nil {
			return err
		}
		if f.Seq != seq+1 || f.Generation != gen || f.Revision != rev {
			return errors.New("frame discontinuity")
		}
		if pipe.page != "" {
			if f.Op != "snapshot" && (seq == 0 || f.Op != "patch") {
				return errors.New("expected native snapshot")
			}
			data, e := pipe.encode(f)
			if e != nil {
				return e
			}
			if len(f.Errors) > 0 {
				log.Printf("scene binding errors=%v", f.Errors)
			}
			if _, e = os.Stdout.Write(data); e != nil {
				os.Exit(1)
			}
			seq = f.Seq
			continue
		}
		if f.Op == "snapshot" {
			routes = map[uint32]uint32{}
			seen := map[uint32]bool{}
			for id, a := range f.Routes {
				if a.Part == "main" {
					a.Part = ""
				}
				if a.State == "default" {
					a.State = ""
				}
				slot, ok := expected[a]
				if !ok || seen[slot] {
					return errors.New("invalid scene route")
				}
				routes[id] = slot
				seen[slot] = true
			}
			if len(routes) != len(expected) || len(f.Values) != len(routes) {
				return errors.New("incomplete scene")
			}
		} else if seq == 0 || f.Op != "patch" {
			return errors.New("expected snapshot")
		}
		if len(f.Errors)+len(f.ComputedErrors) > 0 {
			log.Printf("seq=%d binding errors=%v computed=%v", f.Seq, f.Errors, f.ComputedErrors)
		}
		seq = f.Seq
		data, err := encode(f, routes)
		if err != nil {
			return err
		}
		if _, err = os.Stdout.Write(data); err != nil {
			os.Exit(1)
		}
	}
}
func main() {
	port := flag.Int("port", 8765, "loopback gateway port")
	builtin := flag.Bool("builtin", false, "use Status scene defaults")
	page := flag.String("scene", "", "compiled scene page")
	rev := flag.Uint64("revision", 1, "layout revision")
	path := flag.String("key", "/var/lib/rock3c-lvgl-hmi/display-key", "display key file")
	flag.Parse()
	key, err := os.ReadFile(*path)
	if err != nil {
		log.Fatal(err)
	}
	pipe := nativePipe{page: *page}
	for n := uint64(1); ; n++ {
		err := stream(*port, strings.TrimSpace(string(key)), *rev, n, *builtin, &pipe)
		log.Printf("reconnect: %v", err)
		time.Sleep(500 * time.Millisecond)
	}
}
