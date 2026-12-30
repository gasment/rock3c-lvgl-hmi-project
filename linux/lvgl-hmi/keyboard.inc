// Display-thread input manager. The scene owns its inputs, one shared
// matrix, and their maps for the lifetime of this renderer process.
enum { K_SHOW = 16, K_HIDE, K_FOCUS, K_BLUR, K_CHANGE, K_SUBMIT, K_VERIFY, K_FAIL, K_OK };
enum { PASSWORD = 1, SINGLE = 2, KB_ENABLED = 4, AUTO_SHOW = 8, AUTO_HIDE = 16, AVOID = 32 };
typedef struct input_spec {
    uint32_t flags, limit, delay, interval;
    char hint[1025], digits[13];
    uint32_t pending, started;
    lv_obj_t *wait_bar;
    unsigned used;
    bool error;
    char *bound_text; // Last dynamic value, independent of the editable LVGL buffer.
    lv_obj_t *dots[12];
} input_spec_t;
static struct {
    element_t *kb, *focus, *pad, *pan, *pending;
    bool open, redact_touch_log, upper, caps, symbols, space, moved, repeating;
    int dx, offset;
    uint32_t shift;
    const char *map[64];
    char chars[64][2];
} input;
// Log redaction is intentionally scene-wide, including hidden password fields.
bool scene_sensitive(void) { return input.redact_touch_log; }

static bool input_blocks_swipe(void) {
    return input.open || (input.focus && (input.focus->input->flags & PASSWORD));
}

static void input_emit(element_t *e, uint32_t op) {
    if (action_fd < 0 || !(e->input->flags & (1u << (12 + op - K_FOCUS))))
        return;
    bool exposed = (e->input->flags & (1u << 16)) && (op == K_CHANGE || op == K_SUBMIT);
    const char *text = (e->input->flags & PASSWORD) && !exposed ? "" : lv_textarea_get_text(e->obj);
    uint32_t msg[] = {op, e - tree, ++event_sequence, 0};
    struct iovec parts[] = {{msg, sizeof(msg)}, {(void *)text, strlen(text)}};
    struct msghdr m = {.msg_iov = parts, .msg_iovlen = 2};
    if (sendmsg(action_fd, &m, MSG_DONTWAIT | MSG_NOSIGNAL) < 0)
        fprintf(stderr, "input event not delivered\n");
}
static bool input_available(element_t *e) {
    if (!e || !e->obj || lv_obj_is_disabled(e->obj))
        return false;
    unsigned root = e - tree;
    for (unsigned i = root; i; i = tree[i].parent) {
        vis_phase_t phase = vis_phase(visibility, i);
        if (phase == VIS_EXIT || phase == VIS_HIDDEN)
            return false;
        root = i;
    }
    return !popup_id || popup_id == root;
}
static void input_pan(element_t *e, int offset) {
    if (input.pan && input.pan != e)
        input_pan(input.pan, 0);
    if (!e || input.offset == offset)
        return;
    unsigned id = e - tree;
    vis_style_begin(visibility, id);
    int base = lv_obj_get_style_translate_y(e->obj, 0) - input.offset;
    lv_obj_set_style_translate_y(e->obj, base + offset, 0);
    vis_style_end(visibility, id);
    input.pan = offset ? e : NULL;
    input.offset = offset;
}
static void input_avoid(void) {
    element_t *e = input.focus;
    if (!e || !input.kb || !(e->input->flags & AVOID))
        return;
    element_t *root = e;
    while (root->parent)
        root = tree + root->parent;
    if (vis_phase(visibility, root - tree) != VIS_SHOWN)
        return;
    lv_obj_update_layout(e->obj);
    lv_area_t a;
    lv_obj_get_coords(e->obj, &a);
    int top = lv_display_get_vertical_resolution(lv_obj_get_display(e->obj)) - (int)input.kb->input->limit;
    int base = (root == input.pan ? input.offset : 0);
    input_pan(root, LV_MIN(0, LV_MAX(4 - a.y1 + base, top - 12 - a.y2 + base)));
}
static void key_map(void) {
    element_t *e = input.focus;
    input_spec_t *s = e->input;
    unsigned mode = (s->flags >> 6) & 7, enter = (s->flags >> 9) & 7;
    static const char *const names[] = {"Done", "Next", "Search", "Send", "Go", "Enter"};
    bool numeric = mode == 1 || mode == 2 || mode == 5;
    const char *rows[3] = {"qwertyuiop", "asdfghjkl", "zxcvbnm"};
    if (input.symbols) {
        rows[0] = "1234567890";
        rows[1] = "@#$%&-+()";
        rows[2] = "!?.,:;'/";
    }
    if (input.symbols && input.upper) {
        rows[0] = "~\x60|^<>{}[]";
        rows[1] = "\\_=\"*+/-";
        rows[2] = "!?.,:;@#";
    }
    if (numeric) {
        rows[0] = "123";
        rows[1] = "456";
        rows[2] = "789";
    }
    const char **map = input.map;
    unsigned n = 0, count = 0;
    lv_buttonmatrix_ctrl_t ctrl[64];
    for (int r = 0; r < 3; r++) {
        if (r == 2 && !numeric)
            map[n++] = input.symbols ? (input.upper ? "123" : "#+=") : input.caps ? "Caps" : "Shift";
        for (const char *p = rows[r]; *p; p++) {
            input.chars[n][0] = input.upper && !input.symbols && !numeric ? *p - 32 : *p;
            map[n] = input.chars[n];
            n++;
        }
        if (r == 2 && !numeric)
            map[n++] = "Del";
        map[n++] = "\n";
    }
    if (numeric) {
        if (mode == 2)
            map[n++] = "-";
        if (mode != 1)
            map[n++] = ".";
        map[n++] = "0";
        map[n++] = "Del";
    } else {
        map[n++] = input.symbols ? "ABC" : "123";
        if (mode == 3)
            map[n++] = "@";
        if (mode == 4)
            map[n++] = "/";
        map[n++] = "Space";
        map[n++] = ".";
    }
    map[n++] = names[enter];
    map[n++] = "Hide";
    map[n] = "";
    for (unsigned i = 0; i < n; i++) {
        const char *k = map[i];
        if (*k == '\n')
            continue;
        unsigned width = !strcmp(k, "Space") ? 6 : strlen(k) > 1 && !numeric ? 2 : 1;
        ctrl[count++] = width | LV_BUTTONMATRIX_CTRL_CLICK_TRIG | LV_BUTTONMATRIX_CTRL_NO_REPEAT |
                        (input.kb->input->flags && strlen(k) == 1 ? LV_BUTTONMATRIX_CTRL_POPOVER : 0);
    }
    lv_obj_t *o = input.kb->obj;
    lv_buttonmatrix_set_selected_button(o, LV_BUTTONMATRIX_BUTTON_NONE);
    lv_buttonmatrix_set_map(o, map);
    lv_buttonmatrix_set_ctrl_map(o, ctrl);
}
static void pad_reset(element_t *e);
static void input_set_text(element_t *e, const char *text) {
    if (!strcmp(lv_textarea_get_text(e->obj), text))
        return;
    e->updating_text = true;
    lv_textarea_set_text(e->obj, text);
    e->updating_text = false;
}
static void input_restore(element_t *e) {
    if (e->input->bound_text)
        input_set_text(e, e->input->bound_text);
}
static void input_shown(unsigned id, uint32_t now) {
    (void)now;
    input_restore(tree + id);
}
static void input_focus(element_t *e, bool show) {
    element_t *old = input.focus;
    if (old != e) {
        if (e && input.pad)
            pad_reset(input.pad);
        input.focus = NULL;
        if (input.kb && contact.owner == input.kb) scene_touch_cancel();
        input.space = false;
        input_pan(input.pan, 0);
        if (old) {
            lv_obj_remove_state(old->obj, LV_STATE_FOCUSED);
            lv_obj_send_event(old->obj, LV_EVENT_DEFOCUSED, NULL);
            input_emit(old, K_BLUR);
        }
        input.focus = e;
        if (e) {
            input_restore(e);
            lv_obj_add_state(e->obj, LV_STATE_FOCUSED);
            lv_obj_send_event(e->obj, LV_EVENT_FOCUSED, NULL);
            input_emit(e, K_FOCUS);
            input.upper = input.caps = input.symbols = false;
            input.shift = 0;
        }
    }
    if (!input.kb)
        return;
    show = show && e && (e->input->flags & KB_ENABLED);
    if (show) {
        if (old != e || !input.open)
            key_map();
        lv_obj_move_to_index(input.kb->obj, -1);
    } else
        input_pan(input.pan, 0);
    input.open = show;
    vis_set(visibility, input.kb - tree, VIS_ROUTE, show);
    vis_commit(visibility, lv_tick_get());
    if (show)
        input_avoid();
}
static void input_enter(void) {
    element_t *e = input.focus;
    unsigned enter = (e->input->flags >> 9) & 7;
    if (enter == 5) {
        lv_textarea_add_char(e->obj, '\n');
        return;
    }
    input_emit(e, K_SUBMIT);
    if (enter == 1) {
        for (unsigned i = e - tree + 1; i <= node_count; i++) {
            element_t *t = tree + i;
            if (t->input && !strcmp(t->kind, "input") && (t->input->flags & KB_ENABLED) && input_available(t)) {
                input_focus(t, true);
                return;
            }
        }
    }
    if (e->input->flags & AUTO_HIDE)
        input_focus(NULL, false);
}
static void input_key(const char *key) {
    if (!input.focus || !input.open || !key)
        return;
    lv_obj_t *o = input.focus->obj;
    if (!strcmp(key, "Hide"))
        input_focus(NULL, false);
    else if (!strcmp(key, "Shift") || !strcmp(key, "Caps")) {
        uint32_t now = lv_tick_get();
        input.caps = !input.caps && input.upper && now - input.shift < 350;
        input.upper = input.caps || !input.upper;
        input.shift = now;
        key_map();
    } else if (!strcmp(key, "123") || !strcmp(key, "ABC") || !strcmp(key, "#+=")) {
        input.symbols = strcmp(key, "ABC") != 0;
        input.upper = !strcmp(key, "#+=");
        input.caps = false;
        key_map();
    } else if (!strcmp(key, "Del")) {
        if (!input.repeating)
            lv_textarea_delete_char(o);
    } else if (!strcmp(key, "Space")) {
        if (!input.moved)
            lv_textarea_add_char(o, ' ');
    } else if (strlen(key) == 1) {
        lv_textarea_add_char(o, (unsigned char)*key);
        if (input.upper && !input.caps && !input.symbols) {
            input.upper = false;
            key_map();
        }
    } else
        input_enter();
}
static void keyboard_event(lv_event_t *ev) {
    if (!input.open || !input.focus)
        return;
    lv_obj_t *o = input.kb->obj;
    lv_event_code_t code = lv_event_get_code(ev);
    unsigned i = lv_buttonmatrix_get_selected_button(o);
    const char *k = i == LV_BUTTONMATRIX_BUTTON_NONE ? NULL : lv_buttonmatrix_get_button_text(o, i);
    lv_indev_t *p = lv_indev_active();
    if (code == LV_EVENT_PRESSED) {
        input.moved = input.repeating = false;
        input.space = k && !strcmp(k, "Space");
        if (k && !strcmp(k, "Del")) contact.hold_ms = input.kb->input->delay;
        if (p) {
            lv_point_t pt;
            lv_indev_get_point(p, &pt);
            input.dx = pt.x;
        }
    } else if (code == LV_EVENT_PRESSING) {
        if (!k || strcmp(k, "Del")) contact.hold_ms = 0;
        if (input.space && p) {
            lv_point_t pt;
            lv_indev_get_point(p, &pt);
            int steps = (pt.x - input.dx) / 16;
            if (steps) {
                input.moved = true;
                input.dx += steps * 16;
            }
            while (steps > 0) {
                lv_textarea_cursor_right(input.focus->obj);
                steps--;
            }
            while (steps < 0) {
                lv_textarea_cursor_left(input.focus->obj);
                steps++;
            }
        }
    } else if (code == LV_EVENT_RELEASED || code == LV_EVENT_PRESS_LOST) {
        if (contact.owner == input.kb) contact.hold_ms = 0;
        input.space = false;
    } else if (code == LV_EVENT_VALUE_CHANGED) {
        uint32_t *id = lv_event_get_param(ev);
        if (id)
            input_key(lv_buttonmatrix_get_button_text(o, *id));
    }
}

// LVGL draws both the placeholder and caret relative to this label.
static void field_align(element_t *e) {
    if (!e->input || !(e->input->flags & SINGLE) || strcmp(e->kind, "input"))
        return;
    lv_obj_t *label = lv_textarea_get_label(e->obj);
    lv_flex_align_t pos = lv_obj_get_style_flex_cross_place(e->obj, 0);
    lv_align_t align = pos == LV_FLEX_ALIGN_END ? LV_ALIGN_BOTTOM_LEFT :
                       pos == LV_FLEX_ALIGN_CENTER ? LV_ALIGN_LEFT_MID : LV_ALIGN_TOP_LEFT;
    if (lv_obj_get_style_align(label, 0) != align)
        lv_obj_set_align(label, align);
}

static void password_hide(unsigned id) {
    touch_hidden(id);
    element_t *e = tree + id;
    input_set_text(e, "");
}
static void field_event(lv_event_t *ev) {
    element_t *e = lv_event_get_user_data(ev);
    lv_event_code_t code = lv_event_get_code(ev);
    if (code == LV_EVENT_STYLE_CHANGED || code == LV_EVENT_STATE_CHANGED)
        field_align(e);
    else if (code == LV_EVENT_CLICKED && input_available(e)) {
        input.pending = NULL;
        input_focus(e, (e->input->flags & AUTO_SHOW) || input.open);
    } else if (code == LV_EVENT_VALUE_CHANGED && e == input.focus && !e->updating_text)
        input_emit(e, K_CHANGE);
    else if (code == LV_EVENT_READY && e == input.focus)
        input_enter();
}
enum { PIN_TRAVEL_MS = 320, PIN_FRAME_MS = 16, PIN_SEGMENT = 1000 };
static void pad_progress(input_spec_t *s, uint32_t elapsed) {
    // Absolute time keeps the sweep in sync even after a delayed frame.
    uint32_t t = elapsed % (2 * PIN_TRAVEL_MS);
    if (t > PIN_TRAVEL_MS)
        t = 2 * PIN_TRAVEL_MS - t;
    int32_t x = t * 1000 / PIN_TRAVEL_MS;
    int32_t start = (int32_t)((int64_t)2 * x * x * (3000 - 2 * x) / 1000000);
    // LVGL clamps the range endpoints against each other. Move the leading end first.
    if (start > lv_bar_get_start_value(s->wait_bar)) {
        lv_bar_set_value(s->wait_bar, start + PIN_SEGMENT, LV_ANIM_OFF);
        lv_bar_set_start_value(s->wait_bar, start, LV_ANIM_OFF);
    } else {
        lv_bar_set_start_value(s->wait_bar, start, LV_ANIM_OFF);
        lv_bar_set_value(s->wait_bar, start + PIN_SEGMENT, LV_ANIM_OFF);
    }
}
static void pad_wait(input_spec_t *s, bool pending) {
    if (lv_obj_is_hidden(s->wait_bar) == !pending)
        return;
    if (pending) {
        lv_color_t color = lv_obj_get_style_bg_opa(s->dots[0], 0)
                         ? lv_obj_get_style_bg_color(s->dots[0], 0) : lv_color_hex(0x247ade);
        lv_obj_set_style_bg_color(s->wait_bar, color, 0);
        lv_obj_set_style_bg_color(s->wait_bar, color, LV_PART_INDICATOR);
        pad_progress(s, 0);
    }
    for (unsigned i = 0; i < s->limit; i++)
        lv_obj_set_hidden(s->dots[i], pending);
    lv_obj_set_hidden(s->wait_bar, !pending);
}
static void pad_paint(element_t *e) {
    input_spec_t *s = e->input;
    pad_wait(s, false);
    for (unsigned i = 0; i < s->limit; i++) {
        lv_obj_set_state(s->dots[i], LV_STATE_CHECKED, i < s->used);
        lv_obj_set_disabled(s->dots[i], s->error);
    }
}
static void pad_reset(element_t *e) {
    input_spec_t *s = e->input;
    memset(s->digits, 0, sizeof(s->digits));
    s->pending = s->used = 0;
    s->error = false;
    pad_paint(e);
    if (input.pad == e)
        input.pad = NULL;
}
static void pad_hidden(unsigned id) {
    touch_hidden(id);
    if (input.pad == tree + id)
        pad_reset(input.pad);
}
static void pad_result(element_t *e, bool ok) {
    input_spec_t *s = e->input;
    s->pending = 0;
    if (ok || (s->flags & 2))
        pad_reset(e);
    if (!ok) {
        s->error = true;
        input.pad = e;
        pad_paint(e);
    }
}
static void pad_event(lv_event_t *ev) {
    element_t *e = lv_event_get_user_data(ev);
    input_spec_t *s = e->input;
    if (s->pending || !input_available(e) || !enabled(e))
        return;
    uint32_t *id = lv_event_get_param(ev);
    if (!id || *id > 12)
        return;
    if (input.pad && input.pad != e)
        pad_reset(input.pad);
    input.pad = e;
    s->error = false;
    if (*id == 9) {
        pad_reset(e);
        return;
    }
    if (*id == 11) {
        if (s->used)
            s->digits[--s->used] = 0;
    } else if (*id != 12 && s->used < s->limit)
        s->digits[s->used++] = *id == 10 ? '0' : '1' + *id;
    pad_paint(e);
    if (s->used != s->limit || (!(s->flags & 1) && *id != 12))
        return;
    s->pending = ++event_sequence;
    s->started = lv_tick_get();
    pad_wait(s, true);
    uint32_t msg[] = {K_VERIFY, e - tree, s->pending, 0};
    struct iovec parts[] = {{msg, sizeof(msg)}, {s->digits, s->used}};
    struct msghdr m = {.msg_iov = parts, .msg_iovlen = 2};
    if (action_fd < 0 || sendmsg(action_fd, &m, MSG_DONTWAIT | MSG_NOSIGNAL) < 0)
        pad_result(e, false);
}
static void input_pointer(lv_event_t *ev) {
    if (!input.focus || !(input.focus->input->flags & AUTO_HIDE))
        return;
    lv_obj_t *o = lv_event_get_param(ev);
    if (!input.kb || o == input.kb->obj || o == input.focus->obj ||
        (o && lv_obj_check_type(o, &lv_textarea_class)))
        return;
    input_focus(NULL, false);
}
static bool input_command(unsigned op, unsigned id, uint32_t seq) {
    if (op == K_HIDE) {
        input.pending = NULL;
        input_focus(NULL, false);
        return true;
    }
    if (!id || id > node_count)
        return false;
    element_t *e = tree + id;
    if (!e->input || !input_available(e))
        return false;
    if (op == K_SHOW && input.kb && !strcmp(e->kind, "input") && (e->input->flags & KB_ENABLED)) {
        input.pending = NULL;
        if (enabled(e))
            input_focus(e, true);
        else
            input.pending = e;
        return true;
    }
    if ((op == K_OK || op == K_FAIL) && !strcmp(e->kind, "pinpad") &&
        input.pad == e && seq && seq == e->input->pending) {
        pad_result(e, op == K_OK);
        return true;
    }
    return false;
}
static void input_sync(void) {
    if (input.pad && !input_available(input.pad))
        pad_reset(input.pad);
    if (input.focus && !input_available(input.focus))
        input_focus(NULL, false);
    if (input.pending) {
        element_t *e = input.pending;
        if (!input_available(e))
            input.pending = NULL;
        else if (enabled(e)) {
            input.pending = NULL;
            input_focus(e, true);
        }
    }
    if (input.open)
        input_avoid();
}
static uint32_t input_tick(uint32_t now) {
    uint32_t wait = UINT32_MAX;
    if (input.pad && input.pad->input->pending) {
        uint32_t dt = now - input.pad->input->started;
        if (dt >= 4000)
            pad_result(input.pad, false);
        else {
            pad_progress(input.pad->input, dt);
            wait = LV_MIN(PIN_FRAME_MS - dt % PIN_FRAME_MS, 4000 - dt);
        }
    }
    return wait;
}
static void input_deleted(lv_event_t *ev) {
    element_t *e = lv_event_get_user_data(ev);
    touch_forget(e);
    free(e->input->bound_text);
    e->input->bound_text = NULL;
    if (input.focus == e) {
        input.focus = NULL;
        if (contact.owner == input.kb) contact.hold_ms = 0;
        if (input.pan == e) {
            input.pan = NULL;
            input.offset = 0;
        }
        input_focus(NULL, false);
    }
    if (input.pending == e)
        input.pending = NULL;
    if (input.pad == e)
        input.pad = NULL;
    if (input.kb == e) {
        input.kb = NULL;
        input.open = false;
    }
    e->obj = NULL;
}
static bool input_setup(element_t *e, lv_obj_t *host) {
    input_spec_t *s = e->input;
    lv_obj_t *o;
    if (!strcmp(e->kind, "input")) {
        if (!s->limit || s->limit > 256 || ((s->flags >> 9) & 7) > 5)
            return false;
        o = e->obj = lv_textarea_create(host);
        lv_textarea_set_one_line(o, s->flags & SINGLE);
        lv_textarea_set_max_length(o, s->limit);
        lv_textarea_set_placeholder_text(o, s->hint);
        lv_obj_set_style_anim_duration(o, 0, LV_PART_CURSOR);
        lv_obj_set_style_opa(o, 0, LV_PART_CURSOR);
        lv_obj_set_style_opa(o, 255, LV_PART_CURSOR | LV_STATE_FOCUSED);
        lv_obj_set_style_border_width(o, 2, LV_PART_CURSOR | LV_STATE_FOCUSED);
        lv_obj_set_style_border_side(o, LV_BORDER_SIDE_LEFT, LV_PART_CURSOR | LV_STATE_FOCUSED);
        lv_obj_set_style_outline_width(o, 0, LV_STATE_FOCUSED);
        if (s->flags & PASSWORD) {
            input.redact_touch_log = true;
            lv_textarea_set_password_mode(o, true);
            lv_textarea_set_password_show_time(o, 0);
        }
        lv_textarea_set_text(o, "");
        if (s->flags & SINGLE)
            lv_obj_set_style_flex_cross_place(o, LV_FLEX_ALIGN_CENTER, 0);
    } else if (!strcmp(e->kind, "softkeyboard")) {
        if (input.kb || s->limit < 160 || s->limit > 600 || !s->interval)
            return false;
        input.kb = e;
        o = e->obj = lv_buttonmatrix_create(host);
        lv_obj_set_style_bg_color(o, lv_color_hex(0xdce2ec), 0);
        lv_obj_set_style_border_width(o, 0, 0);
        lv_obj_set_style_bg_color(o, lv_color_white(), LV_PART_ITEMS);
        lv_obj_set_style_bg_color(o, lv_color_hex(0xbedaff), LV_PART_ITEMS | LV_STATE_PRESSED);
        lv_obj_set_style_text_color(o, lv_color_hex(0x172033), LV_PART_ITEMS);
        lv_obj_set_style_radius(o, 8, LV_PART_ITEMS);
#if LV_USE_FREETYPE
        resource_font_size(o, 20, 0);
#endif
        lv_obj_set_style_pad_all(o, 8, 0);
        lv_obj_set_style_pad_gap(o, 6, 0);
        lv_obj_set_style_radius(o, 0, 0);
        lv_obj_set_style_shadow_width(o, 0, LV_PART_ITEMS);
    } else if (!strcmp(e->kind, "pinpad")) {
        if (s->limit < 4 || s->limit > 12 || (s->flags & ~3u))
            return false;
        static const char *const keys[] = {"1", "2", "3",  "\n", "4", "5",   "6",  "\n", "7",
                                           "8", "9", "\n", "C",  "0", "Del", "OK", ""};
        input.redact_touch_log = true;
        o = e->obj = lv_buttonmatrix_create(host);
        lv_buttonmatrix_set_map(o, keys);
        lv_buttonmatrix_set_button_ctrl_all(o, LV_BUTTONMATRIX_CTRL_CLICK_TRIG | LV_BUTTONMATRIX_CTRL_NO_REPEAT);
        lv_obj_set_style_shadow_width(o, 0, LV_PART_ITEMS);
        for (unsigned i = 0; i < s->limit; i++) {
            lv_obj_t *d = s->dots[i] = lv_obj_create(o);
            lv_obj_remove_style_all(d);
            lv_obj_set_clickable(d, false);
            lv_obj_set_scrollable(d, false);
            lv_obj_set_size(d, 12, 12);
            lv_obj_set_style_radius(d, LV_RADIUS_CIRCLE, 0);
            lv_obj_set_style_bg_opa(d, 255, 0);
            lv_obj_set_style_bg_color(d, lv_color_hex(0x94a3b8), 0);
            lv_obj_set_style_bg_color(d, lv_color_hex(0x247ade), LV_STATE_CHECKED);
            lv_obj_set_style_bg_color(d, lv_color_hex(0xdc2626), LV_STATE_DISABLED);
            lv_obj_align(d, LV_ALIGN_TOP_MID, (2 * (int)i + 1 - (int)s->limit) * 10, -26);
        }
        lv_obj_t *bar = s->wait_bar = lv_bar_create(o);
        lv_obj_remove_style_all(bar);
        lv_obj_set_clickable(bar, false);
        lv_obj_set_scrollable(bar, false);
        lv_obj_set_size(bar, s->limit * 20 - 8, 10);
        lv_obj_set_style_max_width(bar, lv_pct(100), 0);
        lv_obj_align(bar, LV_ALIGN_TOP_MID, 0, -25);
        lv_bar_set_mode(bar, LV_BAR_MODE_RANGE);
        lv_bar_set_range(bar, 0, 3 * PIN_SEGMENT);
        lv_obj_set_style_radius(bar, LV_RADIUS_CIRCLE, 0);
        lv_obj_set_style_radius(bar, LV_RADIUS_CIRCLE, LV_PART_INDICATOR);
        lv_obj_set_style_bg_opa(bar, 61, 0);
        lv_obj_set_style_bg_opa(bar, LV_OPA_COVER, LV_PART_INDICATOR);
        lv_obj_set_hidden(bar, true);
        lv_obj_set_style_pad_top(o, 40, 0);
    } else
        return false;
    lv_obj_set_click_focusable(o, false);
    lv_obj_add_event_cb(o, input_deleted, LV_EVENT_DELETE, e);
    return true;
}
