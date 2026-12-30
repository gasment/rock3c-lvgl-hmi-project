package main

import (
	"fmt"
	"hash/fnv"
	"path/filepath"
	"slices"
	"strings"
)

const nativeEntityFile = "esphome-entities.json"

var nativeEntityTypes = map[string][2]uint16{
	"binary_sensor": {listBinarySensor, stateBinarySensor},
	"sensor":        {listSensor, stateSensor},
	"switch":        {listSwitch, stateSwitch},
	"number":        {listNumber, stateNumber},
	"select":        {listSelect, stateSelect},
	"text":          {listText, stateText},
	"text_sensor":   {listTextSensor, stateTextSensor},
	"light":         {listLight, stateLight},
	"button":        {listButton, 0},
}

func nativeCatalog(catalog []localEntityDescription, exposed map[string]bool) []panelEntity {
	var items []panelEntity
	// Retain the keys and object IDs advertised by older versions.
	for _, legacy := range legacyPanelEntities {
		if exposed[legacy.binding] {
			items = append(items, legacy)
		}
	}
	for _, row := range catalog {
		if !exposed[row.ID] || slices.ContainsFunc(legacyPanelEntities, func(item panelEntity) bool { return item.binding == row.ID }) {
			continue
		}
		kinds := nativeEntityTypes[row.Type]
		hash := fnv.New32a()
		_, _ = hash.Write([]byte(row.ID))
		items = append(items, panelEntity{row.ID, strings.TrimPrefix(row.ID, "panel."), row.Name,
			hash.Sum32() | 0x80000000, kinds[0], kinds[1]})
	}
	return items
}

func (n *nativeAPI) loadEntityExposure() error {
	if err := optionalJSON(filepath.Join(n.gateway.data, nativeEntityFile), &n.exposed); err != nil {
		return err
	}
	n.refreshEntityExposure()
	return nil
}

func (n *nativeAPI) saveEntityExposure(ids []string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	catalog := n.gateway.entityCatalog()
	valid := make(map[string]bool, len(catalog))
	for _, row := range catalog {
		valid[row.ID] = nativeEntityTypes[row.Type][0] != 0
	}
	exposed := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !valid[id] {
			return fmt.Errorf("实体 %q 不在可用清单中，请刷新后再保存", id)
		}
		exposed[id] = true
	}
	items := nativeCatalog(catalog, exposed)
	if err := writeJSON(filepath.Join(n.gateway.data, nativeEntityFile), exposed); err != nil {
		return fmt.Errorf("无法保存 ESPHome 实体清单：%w", err)
	}
	n.exposed = exposed
	n.replaceEntitiesLocked(items)
	return nil
}

func (n *nativeAPI) refreshEntityExposure() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.replaceEntitiesLocked(nativeCatalog(n.gateway.entityCatalog(), n.exposed))
}

func (n *nativeAPI) replaceEntitiesLocked(items []panelEntity) {
	if slices.Equal(n.items, items) {
		return
	}
	n.items = items
	// The Native API enumerates the catalog when a client connects.
	n.disconnectLocked()
}
