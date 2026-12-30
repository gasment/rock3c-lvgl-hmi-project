package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"rock3c_lvgl_hmi/backend/scene"
)

func modelCameraAction(name string) bool {
	return name == "model-set-view" || name == "model-reset-view"
}

func cameraCommand(f object, templates bool) (scene.ModelCommand, error) {
	if id, _ := f["target"].(string); strings.TrimSpace(id) == "" {
		return scene.ModelCommand{}, errors.New("需要用 target 指定三维模型控件 ID")
	}
	// At compile time validate all literal members, including the other axis
	// when only one is dynamic. Never mutate the compiled action's fields.
	literal := func(value, fallback any) any {
		if templates && actionTemplate(value) {
			return fallback
		}
		return value
	}
	view := literal(f["view"], "default")
	if v := automationObject(view); v != nil {
		view = map[string]any(v)
		if templates && len(v) == 2 && v["yaw"] != nil && v["pitch"] != nil {
			view = map[string]any{"yaw": literal(v["yaw"], 0), "pitch": literal(v["pitch"], 45)}
		}
	}
	return scene.ParseModelCommand(actionName(f["action"]) == "model-reset-view", view, literal(f["duration"], nil), literal(f["easing"], nil))
}

func cameraTarget(p project, f object) (uint32, string, scene.ModelCommand, error) {
	id, _ := f["target"].(string)
	cmd, err := cameraCommand(f, false)
	if err != nil {
		return 0, id, cmd, err
	}
	if p.Scene == nil || p.Scene.Handles[id] == 0 || p.Scene.Models[id] == nil {
		return 0, id, cmd, fmt.Errorf("未找到三维模型控件 %s", id)
	}
	src := p.Scene.Models[id].Src
	model := p.Scene.Resources[src].Model
	if src == "none" || model == nil {
		return 0, id, cmd, fmt.Errorf("控件 %s 未绑定模型", id)
	}
	if cmd.Kind == 2 && !slices.Contains(model.Views, cmd.View) {
		return 0, id, cmd, fmt.Errorf("模型 %s 没有预设视角 %s", src, cmd.View)
	}
	return uint32(p.Scene.Handles[id]), id, cmd, nil
}

func cameraPayload(c scene.ModelCommand) []byte {
	payload := make([]byte, 0, 20+len(c.View))
	for _, n := range [...]int{c.Kind, c.Yaw, c.Pitch, c.Duration, c.Easing} {
		payload = binary.LittleEndian.AppendUint32(payload, uint32(n))
	}
	return append(payload, c.View...)
}
