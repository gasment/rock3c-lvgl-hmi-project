// Package scene compiles a declarative element tree into LVGL instructions.
// HTML is author input only. Neither the gateway nor the renderer executes it.
package scene

import (
	"encoding/json"
	"fmt"
	"golang.org/x/net/html"
	"strings"
)

type PopupMask struct {
	Color   uint32 `json:"color"`
	Opacity uint8  `json:"opacity"`
	Blur    uint16 `json:"blur"`
	Close   bool   `json:"close"`
}

// InputExposePassword opts in to plaintext change/submit payloads, never focus/blur or PIN.
const InputExposePassword uint32 = 1 << 16

// InputSpec is compiler generated. PIN identifiers and action programs stay in the gateway.
type InputSpec struct {
	Flags          uint32 `json:"flags"`
	Limit          int    `json:"limit"`
	Hint           string `json:"hint,omitempty"`
	RepeatDelay    int    `json:"delay,omitempty"`
	RepeatInterval int    `json:"interval,omitempty"`
}

func (i *InputSpec) Extend(n *Node) { n.Input = i }

type Node struct {
	Model3D      *ModelSpec        `json:"model_3d,omitempty"`
	Roller       *RollerSpec       `json:"roller,omitempty"`
	Slider       *SliderSpec       `json:"slider,omitempty"`
	Input        *InputSpec        `json:"input,omitempty"`
	Popup        *PopupMask        `json:"popup,omitempty"`
	Options      []int32           `json:"options,omitempty"`
	ID           string            `json:"id"`
	Type         string            `json:"type"`
	YAML         string            `json:"yaml"`
	Class        string            `json:"class,omitempty"`
	Style        string            `json:"style,omitempty"`
	Tag          string            `json:"tag,omitempty"`
	Text         string            `json:"text,omitempty"`
	Attrs        map[string]string `json:"attrs,omitempty"`
	Children     []Node            `json:"children,omitempty"`
	ButtonMatrix *ButtonMatrix     `json:"buttonmatrix,omitempty"`
	PartStyles   []PartStyle       `json:"partStyles,omitempty"`
}
type Layout struct {
	Version   int
	HTML      string
	ScenePage string `json:"scene_page"`
	Pages     map[string]struct{ Containers, Popups []Node }
}

func parseElement(el *html.Node, depth int) (Node, error) {
	n := Node{Tag: el.Data, Type: "blank", Attrs: map[string]string{}}
	if depth > 16 {
		return n, fmt.Errorf("HTML 嵌套超过 16 层")
	}
	switch el.Data {
	case "button":
		n.Type = "button"
	case "div", "section", "article", "header", "main", "aside", "span", "label", "p", "output", "progress", "meter", "input", "h1", "h2", "h3":
	default:
		return n, fmt.Errorf("不支持的元素 %s", el.Data)
	}
	for _, a := range el.Attr {
		switch a.Key {
		case "class":
			n.Class = a.Val
		case "id":
			n.ID = a.Val
		case "style":
			n.Style = a.Val
		default:
			if strings.HasPrefix(a.Key, "on") {
				return n, fmt.Errorf("不允许 HTML 脚本事件")
			}
			n.Attrs[a.Key] = a.Val
		}
	}
	for child := el.FirstChild; child != nil; child = child.NextSibling {
		switch child.Type {
		case html.ElementNode:
			c, e := parseElement(child, depth+1)
			if e != nil {
				return n, e
			}
			n.Children = append(n.Children, c)
		case html.TextNode:
			n.Text += strings.TrimSpace(child.Data)
		}
	}
	if n.Text != "" && len(n.Children) > 0 {
		return n, fmt.Errorf("%s 混合文本请使用 span", n.ID)
	}
	return n, nil
}

// Expand replaces only the selected page's containers. Source remains editable.
func Expand(src json.RawMessage) (json.RawMessage, error) {
	var in struct {
		HTML      string
		ScenePage string `json:"scene_page"`
	}
	if err := json.Unmarshal(src, &in); err != nil {
		return nil, err
	}
	if in.HTML == "" {
		return src, nil
	}
	root, e := html.Parse(strings.NewReader(in.HTML))
	if e != nil {
		return nil, e
	}
	var nodes []Node
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "html" || n.Data == "body" || n.Data == "head" {
			continue
		}
		if n.Parent.Data == "head" {
			return nil, fmt.Errorf("请将样式放在 layout.css")
		}
		if n.Parent.Data != "body" {
			continue
		}
		el, e := parseElement(n, 1)
		if e != nil {
			return nil, e
		}
		nodes = append(nodes, el)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	var pages map[string]map[string]json.RawMessage
	if json.Unmarshal(doc["pages"], &pages) != nil || pages[in.ScenePage] == nil {
		return nil, fmt.Errorf("无效 scene_page")
	}
	pages[in.ScenePage]["containers"], _ = json.Marshal(nodes)
	doc["pages"], _ = json.Marshal(pages)
	return json.Marshal(doc)
}
