package scene

import (
	"fmt"
	"strings"
)

// Keep these in sync with the SCN reader in linux/lvgl-hmi/scene.c.
const (
	MaxSceneNodes     = 2048
	MaxDynamicRoutes  = 16384
	MaxStaticRoutes   = 32768
	MaxSceneBytes     = 3 << 20
	MaxModelInstances = 8
	MaxModelBytes     = 64 << 20
	MaxModelVertices  = 1_000_000
)

type RouteCounts struct {
	Dynamic int `json:"dynamic"`
	Static  int `json:"static"`
}

// Stats describes native objects and emitted routes, after lowering.
// Internal bookkeeping is only used to combine isolated draft encodings.
type Stats struct {
	Nodes    int                    `json:"nodes"`
	Reserved int                    `json:"reserved"`
	Dynamic  int                    `json:"dynamic"`
	Static   int                    `json:"static"`
	Bytes    int                    `json:"bytes"`
	Widgets  map[string]RouteCounts `json:"widgets"`

	header, matrixKeys, matrixText int
	// Geometry is accounted per native instance, including repeated sources.
	modelInstances, modelBytes, modelVertices int
	matrix, interactions                      bool
}

// Add combines disjoint draft encodings made with the same resource manifest.
// SCN4 writes a matrix extension length per object and an item index per
// route, even on non-matrix widgets. Interaction words are also scene-wide.
func (s *Stats) Add(part *Stats) {
	if s.header == 0 {
		s.header = part.header
		s.Bytes = part.header
	}
	s.Bytes += part.Bytes - part.header
	if part.interactions != s.interactions {
		missing := s
		if s.interactions {
			missing = part
		}
		s.Bytes += 8 * missing.Nodes
		s.interactions = true
	}
	if part.matrix != s.matrix {
		missing := s
		if s.matrix {
			missing = part
		}
		s.Bytes += 4 * (missing.Nodes + missing.Dynamic + missing.Static)
		s.matrix = true
	}
	s.Nodes += part.Nodes
	s.Reserved = min(3, s.Reserved+part.Reserved)
	s.Dynamic += part.Dynamic
	s.Static += part.Static
	s.matrixKeys += part.matrixKeys
	s.matrixText += part.matrixText
	s.modelInstances += part.modelInstances
	s.modelBytes += part.modelBytes
	s.modelVertices += part.modelVertices
	if s.Widgets == nil {
		s.Widgets = make(map[string]RouteCounts)
	}
	for id, counts := range part.Widgets {
		s.Widgets[id] = counts
	}
}

type CapacityError struct {
	Stats *Stats
}

func (s *Stats) MatrixUsage() (keys, text, maxKeys, maxText int) {
	return s.matrixKeys, s.matrixText, maxSceneMatrixKeys, maxSceneMatrixText
}

func (s *Stats) ModelUsage() (instances, bytes, vertices int) {
	return s.modelInstances, s.modelBytes, s.modelVertices
}

func (s *Stats) Check() error {
	if s.Nodes > MaxSceneNodes+s.Reserved || s.Dynamic > MaxDynamicRoutes ||
		s.Static > MaxStaticRoutes || s.Bytes > MaxSceneBytes ||
		s.matrixKeys > maxSceneMatrixKeys || s.matrixText > maxSceneMatrixText ||
		s.modelInstances > MaxModelInstances || s.modelBytes > MaxModelBytes || s.modelVertices > MaxModelVertices {
		return &CapacityError{Stats: s}
	}
	return nil
}

func (e *CapacityError) Error() string {
	s := e.Stats
	var exceeded []string
	check := func(label string, used, limit int) {
		if used > limit {
			exceeded = append(exceeded, fmt.Sprintf("%s %d / %d", label, used, limit))
		}
	}
	check("动态路由", s.Dynamic, MaxDynamicRoutes)
	check("静态路由", s.Static, MaxStaticRoutes)
	check("场景描述字节数", s.Bytes, MaxSceneBytes)
	check("场景节点", s.Nodes-s.Reserved, MaxSceneNodes)
	check("矩阵按键", s.matrixKeys, maxSceneMatrixKeys)
	check("矩阵文本字节数", s.matrixText, maxSceneMatrixText)
	check("三维模型实例", s.modelInstances, MaxModelInstances)
	check("三维模型字节数", s.modelBytes, MaxModelBytes)
	check("三维模型顶点数", s.modelVertices, MaxModelVertices)
	return "场景描述超限 · " + strings.Join(exceeded, "，")
}
