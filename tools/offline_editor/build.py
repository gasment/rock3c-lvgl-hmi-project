"""Extract the gateway's draft and preview functions for the offline WASM target."""
from pathlib import Path
import json, shutil, sys

ROOT = Path(__file__).resolve().parents[2]
OUT = ROOT/'tools/offline_editor'
CORE = ROOT/'.cache/offline-core'

def extract(source, begin, end=None):
    s = (ROOT/'backend'/source).read_text()
    start = s.index(begin)
    return s[start:s.index(end, start) if end else len(s)].strip()+'\n'

def core():
    CORE.mkdir(exist_ok=True, parents=True)
    # Expose the runtime dependency index only in this WASM build. Include
    # computed variables, selectors and reads of as-yet missing entities.
    ext = ROOT/'.cache/offline-binding'
    ext.mkdir(exist_ok=True)
    src = ext/'dependencies.go'
    src.write_text("""package binding
import ("slices"; "strings")
func (e *Engine) OfflineDependencies() []string {
    ids := []string{}
    if e != nil {
        for k := range e.reverse {
            if k == "@keys" || (entityID.MatchString(k) && !strings.HasPrefix(k,"panel.")) {
                ids = append(ids, k)
            }
        }
        slices.Sort(ids)
    }
    return ids
}
func (d *DraftEngine) OfflineDependencies() []string {return d.engine.OfflineDependencies()}
""")
    (CORE/'overlay.json').write_text(json.dumps({'Replace':{str(ROOT/'backend/binding/zz_offline.go'):str(src)}}))
    # Use the real gateway's draft delta, slot routing and capacity algorithms.
    # Generated files stay outside both the product and the published site.
    e, s = 'edit_preview.go','styles.go'
    shared = """package main
import (
 "encoding/json"
 "fmt"
 "maps"
 "reflect"
 "slices"
 "strconv"
 "strings"
 "rock3c_lvgl_hmi/backend/editor"
 "rock3c_lvgl_hmi/backend/scene"
 "rock3c_lvgl_hmi/backend/csslv"
 "rock3c_lvgl_hmi/backend/binding"
)
"""
    shared += extract(e,'type editRequest struct','const editTTL')
    shared += extract(e,'func (s *editSession) patch','func (g *gateway) previewEdit')
    shared += extract(e,'func previewDefinitions','func (s *editSession) build')
    shared += extract(e,'type validatedWidget struct','func (s *editSession) validate')
    shared += extract(e,'type editIndex struct')
    shared += extract(s,'func filterResourceSlots','func (g *gateway) previewStyles')
    shared += extract(s,'func previewAddress').replace('matrixtext.IsText','isText')
    shared += extract('internal/matrixtext/slots.go','var Names','func HasExtra').replace('IsText','isText')
    shared += extract('edit_capacity.go','type draftCapacity struct')
    validation = extract(e,'func (s *editSession) validate','// Deltas carry')
    a = validation.index('a := map[string]map[string]any{}')
    b = validation.index('local := appendStyles',a)
    shared += validation[:a]+'actions := masks(n.ID,result)\nvar err error\n'+validation[b:].replace('interactionTable(actions)','actions')
    (CORE/'shared.go').write_text(shared)
    for path in (OUT/'wasm').glob('*.go'):
        shutil.copyfile(path,CORE/path.name)

if __name__ == '__main__' and sys.argv[1]=='core':
    core()
