package binding

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"rock3c_lvgl_hmi/backend/csslv"
)

// Lookup converts only the entries read by the expression. The memo is
// invocation-local: both aliases see the same object, never a Go map.
type lookup struct {
	prefix string
	read   deps
	keys   func() []string
	has    func(string) bool
	load   func(string) goja.Value
	memo   map[string]goja.Value
}

func (d *lookup) Has(k string) bool { d.read[d.prefix+k] = true; return d.has(k) }
func (d *lookup) Get(k string) goja.Value {
	if !d.Has(k) {
		return nil
	}
	if d.memo == nil {
		d.memo = map[string]goja.Value{}
	}
	if v, ok := d.memo[k]; ok {
		return v
	}
	v := d.load(k)
	d.memo[k] = v
	return v
}
func (d *lookup) Keys() []string {
	if d.prefix == "" {
		d.read["@keys"] = true
	}
	return d.keys()
}
func (*lookup) Set(string, goja.Value) bool { return false }
func (*lookup) Delete(string) bool          { return false }

var setup = goja.MustCompile("context.js", `
(function(states,css,entityHelpers){
 const freeze=Object.freeze, keys=Object.keys, parse=JSON.parse;
 function deep(v){
  if(v && typeof v==="object"){
   const names=keys(v);
   for(let i=0;i<names.length;i++){
    const child=v[names[i]];
    if(child && typeof child==="object") deep(child);
   }
   freeze(v);
  }
  return v;
 }
 const number=(v,f=0)=>v==null || v==="" || !Number.isFinite(Number(v)) ? f : Number(v);
 const clamp=(v,a,b)=>Math.min(b,Math.max(a,v));
 const helpers=freeze({
  state:entityHelpers.state,
  attr:(id,k,f)=>states[id]?.attributes?.[k] ?? f,
  available:id=>states[id]?.available===true,
  number,clamp,css,isLegal:entityHelpers.isLegal,timeAgo:entityHelpers.timeAgo,
  timerRemaining:entityHelpers.timerRemaining,
  cssVar:(key,f)=>css("var("+key+(f===undefined?"":","+f)+")"),
  map:(v,a,b,c,d)=>c+(v-a)*(d-c)/(b-a),
  formatNumber:(v,p=0)=>number(v).toFixed(p),
  localize:e=>e?.available ? [e.state,e.attributes?.unit_of_measurement].filter(v=>v!=null).join(" ") : "--",
  colorMix:(a,b,t)=>"#"+[1,3,5].map(i=>{
   const x=parseInt(a.slice(i,i+2),16),y=parseInt(b.slice(i,i+2),16);
   return Math.round(x+(y-x)*clamp(t,0,1)).toString(16).padStart(2,"0");
  }).join("")
 });
 return [s=>deep(parse(s)),helpers,freeze({states})];
})`, true)

// A realm belongs to one expression. The lookup handlers point to a snapshot
// only during a call. They never retain live Go maps between batches.
type realm struct {
	vm                      *goja.Runtime
	call, decode            goja.Callable
	uses                    int
	states, computed, theme lookup
	args                    [8]goja.Value
	snapshot                *batchInputs
	decodeTimeout           bool
	values                  map[string]any
}

// Cache only encoded JSON, never Goja objects. A new cache is created for
// each immutable batch, including full re-evaluations of the same snapshot.
type batchInputs struct {
	Snapshot
	draft   bool
	now     time.Time
	attrs   sync.Map
	retries atomic.Uint32
}
type attrKey struct {
	entity, field string
	slot          int
}
type encodedAttr struct {
	once sync.Once
	json string
	err  error
}

func (s *batchInputs) encoded(k attrKey, raw any) (string, error) {
	entry, ok := s.attrs.Load(k)
	if !ok {
		entry, _ = s.attrs.LoadOrStore(k, &encodedAttr{})
	}
	a := entry.(*encodedAttr)
	a.once.Do(func() {
		b, err := json.Marshal(raw)
		a.json, a.err = string(b), err
	})
	return a.json, a.err
}

func (r *realm) frozen(value any) goja.Value {
	return r.freeze(value, attrKey{})
}

func (r *realm) freeze(value any, k attrKey) goja.Value {
	switch value.(type) {
	case nil, string, float64, float32, int, int32, int64, uint, uint32, uint64, bool:
		return r.vm.ToValue(value)
	}
	var data string
	var err error
	if k.entity != "" && r.snapshot != nil {
		data, err = r.snapshot.encoded(k, value)
	} else {
		var b []byte
		b, err = json.Marshal(value)
		data = string(b)
	}
	if err != nil {
		panic(r.vm.NewTypeError("不可序列化的输入"))
	}
	v, err := r.decode(goja.Undefined(), r.vm.ToValue(data))
	if err != nil {
		// Nested Goja calls return an interrupt here before the outer call
		// sees it. Preserve its cause even if JS catches the conversion error.
		var interrupt *goja.InterruptedError
		if errors.As(err, &interrupt) {
			r.decodeTimeout = true
		}
		panic(r.vm.NewTypeError("输入转换失败"))
	}
	return v
}

// Entity objects are read-only. Materialize only accessed attributes;
// nested arrays and objects still use the deep-frozen JSON representation.
type fields struct {
	r      *realm
	entity string
	data   map[string]any
	cache  map[string]goja.Value
}

func (f *fields) Keys() []string    { return slices.Sorted(maps.Keys(f.data)) }
func (f *fields) Has(k string) bool { _, ok := f.data[k]; return ok }
func (f *fields) Get(k string) goja.Value {
	if v, ok := f.cache[k]; ok {
		return v
	}
	raw, ok := f.data[k]
	if !ok {
		return nil
	}
	if f.cache == nil {
		f.cache = map[string]goja.Value{}
	}
	v := f.r.freeze(raw, attrKey{entity: f.entity, field: k})
	f.cache[k] = v
	return v
}
func (*fields) Set(string, goja.Value) bool { return false }
func (*fields) Delete(string) bool          { return false }

func (r *realm) entity(k string) goja.Value {
	e := r.snapshot.States[k]
	attrs := r.vm.NewDynamicObject(&fields{r: r, entity: k, data: e.Attributes})
	return r.vm.NewDynamicObject(&fields{r: r, data: map[string]any{
		"entity_id": k, "state": e.State, "last_changed": e.Changed, "last_updated": e.Updated, "available": e.Available, "attributes": nil,
	}, cache: map[string]goja.Value{"attributes": attrs}})
}

func (r *realm) init(x expression, public bool) error {
	vm := r.vm
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	vm.SetMaxCallStackSize(128)
	r.states = lookup{
		keys: func() []string { return slices.Sorted(maps.Keys(r.snapshot.States)) },
		has:  func(k string) bool { _, ok := r.snapshot.States[k]; return ok },
		load: r.entity,
	}
	r.computed = lookup{prefix: "computed:",
		keys: func() []string { return slices.Sorted(maps.Keys(r.values)) },
		has:  func(k string) bool { _, ok := r.values[k]; return ok },
		load: func(k string) goja.Value { return vm.ToValue(r.values[k]) },
	}
	r.theme = lookup{prefix: "theme:",
		keys: func() []string { r.theme.read["@theme"] = true; return slices.Sorted(maps.Keys(r.snapshot.Theme)) },
		has:  func(k string) bool { r.theme.read["@theme"] = true; _, ok := r.snapshot.Theme[k]; return ok },
		load: func(k string) goja.Value { return r.frozen(r.snapshot.Theme[k]) },
	}
	table := func(h *lookup) *goja.Object { o := vm.NewDynamicObject(h); o.SetPrototype(nil); return o }
	states := table(&r.states)
	init, err := vm.RunProgram(setup)
	if err != nil {
		return err
	}
	fn, _ := goja.AssertFunction(init)
	css := vm.ToValue(func(call goja.FunctionCall) goja.Value {
		v, err := csslv.Resolve(call.Argument(0).String(), r.snapshot.CSS, func(k string) { r.states.read["css:"+k] = true })
		if err != nil {
			panic(vm.NewTypeError("%s", err))
		}
		return vm.ToValue(v)
	})
	helpers, err := newEntityHelpers(vm, states, func() time.Time {
		return r.snapshot.now
	}, func() {
		r.states.read[minuteKey] = true
	})
	if err != nil {
		return err
	}
	ctx, err := fn(goja.Undefined(), states, css, helpers)
	if err != nil {
		return err
	}
	obj := ctx.ToObject(vm)
	if err := vm.Set("cssVar", obj.Get("1").ToObject(vm).Get("cssVar")); err != nil {
		return err
	}
	r.decode, _ = goja.AssertFunction(obj.Get("0"))
	if x.Variables == nil {
		x.Variables = map[string]any{}
	}
	if x.Config == nil {
		x.Config = map[string]any{}
	}
	ex := vm.Try(func() {
		r.args = [8]goja.Value{goja.Undefined(), states, r.frozen(x.Variables), obj.Get("1"), table(&r.theme), r.frozen(x.Config), obj.Get("2"), goja.Undefined()}
		if !public {
			r.args[7] = table(&r.computed)
		}
	})
	if ex != nil {
		return errors.New("上下文转换失败")
	}
	f, err := vm.RunProgram(x.code)
	if err != nil {
		return err
	}
	r.call, _ = goja.AssertFunction(f)
	if r.call == nil {
		return errors.New("模板函数无效")
	}
	return nil
}

var errTemplateTimeout = errors.New("模板执行超时")

// Retry transient interrupts before committing results or sibling inputs.
// Limit extra work even for a batch of non-terminating templates.
func (x expression) run(s *batchInputs, values map[string]any, read deps, public bool) (any, error) {
	v, err := x.attempt(s, values, read, public)
	if !errors.Is(err, errTemplateTimeout) || x.deferred || s.retries.Add(1) > 4 {
		return v, err
	}
	retryRead := deps{}
	v, err = x.attempt(s, values, retryRead, public)
	if err == nil {
		clear(read)
	}
	maps.Copy(read, retryRead)
	return v, err
}

func (x expression) attempt(s *batchInputs, values map[string]any, read deps, public bool) (output any, failure error) {
	r := x.realm
	if r == nil {
		r = &realm{}
	}
	if r.vm == nil || r.uses >= 1024 {
		*r = realm{vm: goja.New()}
		if err := r.init(x, public); err != nil {
			*r = realm{}
			return nil, err
		}
	}
	r.uses++
	vm := r.vm
	r.snapshot, r.values = s, values
	r.states.read, r.theme.read, r.computed.read = read, read, read
	if s.draft {
		// Use Goja's usual sources. Record only executed reads, including
		// aliases, without subscribing to a ticker or retaining a draft VM.
		vm.SetTimeSource(func() time.Time {
			read[draftVolatile] = true
			return time.Now()
		})
		vm.SetRandSource(func() float64 {
			read[draftVolatile] = true
			return rand.Float64()
		})
	}
	timer := time.AfterFunc(15*time.Millisecond, func() { vm.Interrupt("timeout") })
	defer func() {
		stopped := timer.Stop()
		if r.decodeTimeout {
			output, failure = nil, errTemplateTimeout
		}
		if !stopped || failure != nil {
			*r = realm{}
			return
		}
		r.snapshot, r.values = nil, nil
		r.args[0] = goja.Undefined()
		for _, d := range []*lookup{&r.states, &r.computed, &r.theme} {
			d.read = nil
			clear(d.memo)
		}
	}()
	if x.Entity != "" {
		if v := r.states.Get(x.Entity); v != nil {
			r.args[0] = v
		}
	}
	if x.Input != "" {
		vars := maps.Clone(x.Variables)
		if vars == nil {
			vars = map[string]any{}
		}
		vars[x.InputVariable] = x.inputValue
		if ex := vm.Try(func() { r.args[2] = r.frozen(vars) }); ex != nil {
			return nil, errors.New("无法设置模板输入")
		}
	}
	args := r.args[:]
	if x.Row != nil {
		args = append(args, vm.ToValue(x.Row.Index), vm.ToValue(x.rowKey))
		if x.rowOnly {
			var item goja.Value
			if ex := vm.Try(func() { item = r.freeze(x.rowItem, attrKey{x.Entity, x.Row.Path, x.Row.Index + 1}) }); ex != nil {
				return nil, errors.New("列表项转换失败")
			}
			args = append(args, item)
		}
	}
	result, runErr := r.call(goja.Undefined(), args...)
	if runErr != nil {
		var interrupt *goja.InterruptedError
		if errors.As(runErr, &interrupt) {
			return nil, errTemplateTimeout
		}
		if exc, ok := runErr.(*goja.Exception); ok {
			for _, frame := range exc.Stack() {
				if p := frame.Position(); p.Filename == "binding.js" {
					return nil, fmt.Errorf("模板执行异常（第 %d 行，第 %d 列）", p.Line-1, p.Column)
				}
			}
			if _, object := exc.Value().(*goja.Object); object {
				return nil, errors.New("模板执行异常，请检查实体和属性")
			}
		}
		return nil, fmt.Errorf("模板执行失败: %w", runErr)
	}
	if x.Projection != "" && (goja.IsUndefined(result) || goja.IsNull(result)) {
		return nil, nil
	}
	if _, object := result.(*goja.Object); object || goja.IsUndefined(result) || goja.IsNull(result) {
		return nil, errors.New("模板须 return 标量值")
	}
	return result.Export(), nil
}
