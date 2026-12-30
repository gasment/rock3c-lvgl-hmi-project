package scene

// ModelAsset is the small, immutable part of a validated HMI3D file that
// belongs in a project. Geometry and visibility data stay in the hash cache.
type ModelAsset struct {
	Bytes    int           `json:"bytes"`
	Vertices int           `json:"vertices"`
	Initial  string        `json:"initial"`
	Views    []string      `json:"views"`
	Devices  []ModelDevice `json:"devices"`
}

type ModelDevice struct {
	ID      string   `json:"id"`
	Anchors []string `json:"anchors"`
	Lights  int      `json:"lights"`
	Flows   int      `json:"flows"`
}
