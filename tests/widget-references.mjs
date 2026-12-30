import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import vm from "node:vm";

const editor = vm.createContext({});
for (const name of ["js-yaml-5.5.0.min", "code-editor", "widget-references"]) {
  vm.runInContext(await readFile(new URL("../backend/web/" + name + ".js", import.meta.url), "utf8"), editor);
}
const ids = new Map([["lamp", "image_3"], ["input", "textarea_2"], ["page", "box_4"], ["dialog", "popup_8"]]);
const remap = (text, groups) => editor.remapWidgetReferences(text, ids, groups);
const parse = (text, groups) => editor.jsyaml.load(remap(text, groups));

const source = `# do not touch lamp
name: lamp
src: lamp
checked_button: lamp
rows:
  - - id: lamp
      text: lamp
      tap_action: {animation: {target: lamp, operation: stop}} # lamp
      hold_action: {action: widget_disabled, target: external, value: true}
common_row:
  tap_action: {action: show-keyboard, target: 'input'}
slide_action:
  - action: call-service
    service: light.turn_on
    data: {action: animation, target: lamp}
    target: {entity_id: light.lamp}
  - action: set-css-variable
    variable: --demo
    value: lamp
  - action: js
    code: '[[[ return "lamp"; ]]]'
`;
assert.equal(remap(source), source.replace("target: lamp, operation", "target: image_3, operation")
  .replace("target: 'input'", "target: 'textarea_2'"));
const chain = parse(`show_container: {all: [{not: {variable: --hmi-current-page, equals: page}}]}
on_change:
  action:
    - if:
        condition: {variable: --hmi-current-page, value: page}
        then:
          choose:
            - condition: true
              then: {action: open_popup, popup_id: dialog}
          default:
            - action: navigate
              navigation_path: /old/page/?target=page#page
        else:
          repeat:
            count: 2
            then:
              - wait_until:
                  condition: false
                  timeout: 250ms
                  on_timeout:
                    action: multi-actions
                    actions:
                      - {action: widget-disabled, target: '[[[ return "lamp"; ]]]', value: false}
                      - {action: close-popup, popup: dialog}
                      - {action: popup, popup: '[[[ return variables.dialog; ]]]'}
`);
assert.equal(chain.show_container.all[0].not.equals, "box_4");
const branch = chain.on_change.action[0].if;
assert.equal(branch.condition.value, "box_4");
assert.equal(branch.then.choose[0].then.popup_id, "popup_8");
assert.equal(branch.then.default[0].navigation_path, "/old/box_4/?target=page#page");
const actions = branch.else.repeat.then[0].wait_until.on_timeout.actions;
assert.equal(actions[0].target, '[[[ return "image_3"; ]]]');
assert.equal(actions[1].popup, "popup_8");
assert.equal(actions[2].popup, '[[[ return variables.dialog; ]]]');
const alias = parse("text: &name lamp\non_success: &a {action: animation, target: *name}\non_error: *a\n");
assert.equal(alias.text, "lamp");
assert.equal(alias.on_success.target, "image_3");
assert.equal(alias.on_error.target, "image_3");
const group = "page_group: lamp\nvisibilityGroup: lamp\n";
assert.equal(remap(group), group);
assert.equal(remap(group, new Map([["lamp", "new_group"]])), group.replaceAll("lamp", "new_group"));
const isolated = parse(group, new Map([["lamp", null]]));
assert.equal(isolated.page_group, undefined);
assert.equal(isolated.visibilityGroup, "lamp");
console.log("Widget reference remapping OK");
