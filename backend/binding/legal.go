package binding

import (
	"time"

	"github.com/dop251/goja"
)

// Bindings pass their dependency-tracking table. Actions replace global states
// at each step, so their helper resolves it only when the template calls it.
var entityHelperFactory = goja.MustCompile("entityHelpers.js", `
(function(table, remaining) {
 const finite = Number.isFinite, integer = Number.isSafeInteger;
 const own = Function.prototype.call.bind(Object.prototype.hasOwnProperty);
 const decimal = /^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/;
 function resolve(path, requireAvailable) {
   if (typeof path !== "string" || !path) return;
   // Read only the root ID so missing attributes also subscribe to the entity.
   const domain = path.indexOf(".");
   const end = domain < 0 ? -1 : path.indexOf(".", domain + 1);
   const e = (table ?? states)[end < 0 ? path : path.slice(0, end)];
   if (!e || (requireAvailable && e.available !== true)) return;
   if (end < 0) return e.state;
   const suffix = path.slice(end + 1);
   if (suffix === "state") return e.state;
   const prefix = "attributes.";
   if (!suffix.startsWith(prefix)) return;
   let v = e.attributes;
   const keys = suffix.slice(prefix.length).split(".");
   for (let i = 0; i < keys.length; i++) {
     const k = keys[i];
     if (!k || v === null || typeof v !== "object" || !own(v, k)) return;
     v = v[k];
   }
   return v;
 }
 function state(path, fallback) {
   return resolve(path, false) ?? fallback;
 }
 function isLegal(path, type, min, max) {
   let v = resolve(path, true);
   if (typeof v === "string") {
     v = v.trim();
     if (!v || /^(unknown|unavailable)$/i.test(v)) return false;
   }
   if (type === "string" || type === "bool") {
     if (min !== undefined || max !== undefined) return false;
     return type === "string" ? typeof v === "string" : typeof v === "boolean";
   }
   if (type !== "int" && type !== "float" && type !== "number") return false;
   if (typeof v === "string" && decimal.test(v)) v = +v;
   if (!finite(v) || (type === "int" && !integer(v))) return false;
   return (min === undefined || (finite(min) && v >= min)) &&
          (max === undefined || (finite(max) && v <= max));
 }
 function timerRemaining(timer, fallback) {
   const e = typeof timer === "string" ? (table ?? states)[timer] : timer;
   const missing = typeof fallback === "string" ? fallback : "--:--";
   if (!e || e.available !== true) return missing;
   const state = e.state;
   if (state === "idle") return "00:00";
   if (state !== "active" && state !== "paused") return missing;
   const value = e.attributes?.[state === "active" ? "finishes_at" : "remaining"];
   return remaining(state, value) ?? missing;
 }
 return {state, isLegal, timerRemaining};
})`, true)

// NewEntityHelpers installs read-only type names and shared accessors once per template VM.
func NewEntityHelpers(vm *goja.Runtime, table goja.Value) (*goja.Object, error) {
	return newEntityHelpers(vm, table, time.Now, func() {})
}

func newEntityHelpers(vm *goja.Runtime, table goja.Value, now func() time.Time, watchMinute func()) (*goja.Object, error) {
	for _, name := range []string{"float", "int", "number", "bool", "string"} {
		if err := vm.GlobalObject().DefineDataProperty(name, vm.ToValue(name), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE); err != nil {
			return nil, err
		}
	}
	f, err := vm.RunProgram(entityHelperFactory)
	if err != nil {
		return nil, err
	}
	makeHelper, _ := goja.AssertFunction(f)
	helpers, err := makeHelper(goja.Undefined(), table, timerRemainingHelper(vm, now, watchMinute))
	if err != nil {
		return nil, err
	}
	obj := helpers.ToObject(vm)
	return obj, obj.Set("timeAgo", timeAgoHelper(vm, func() time.Time {
		watchMinute()
		return now()
	}))
}
