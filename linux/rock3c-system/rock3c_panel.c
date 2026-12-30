// SPDX-License-Identifier: GPL-2.0-only
#include <linux/backlight.h>
#include <linux/delay.h>
#include <linux/fb.h>
#include <linux/i2c.h>
#include <linux/ktime.h>
#include <linux/media-bus-format.h>
#include <linux/module.h>
#include <linux/mutex.h>
#include <linux/of.h>
#include <linux/regulator/consumer.h>
#include <linux/workqueue.h>
#include <drm/drm_connector.h>
#include <drm/drm_mipi_dsi.h>
#include <drm/drm_modes.h>
#include <drm/drm_of.h>
#include <drm/drm_panel.h>
#include <video/of_display_timing.h>
#include <video/mipi_display.h>

#define MCU_ADDR 0x45
#define MCU_TOUCH 0x94
#define MCU_LCD 0x95
#define MCU_PWM 0x96
#define MCU_SIZE 0x97
#define LCD_RESET_RELEASED 0x13
#define LCD_BACKLIGHT_ON 0x17
#define MAX_PWM 255

/* Optional export. Stock kernels continue to use Weston DPMS. */
extern int dw_mipi_dsi_rock3c_live_display(struct mipi_dsi_device *dsi, int enable);

struct rock3c_panel {
	struct drm_panel panel;
	struct mipi_dsi_device *dsi;
	struct i2c_client *mcu;
	struct regulator *supply;
	struct backlight_device *backlight;
	struct drm_display_mode mode;
	enum drm_panel_orientation orientation;
	struct mutex lock;
	struct delayed_work wake_fade;
	const u8 *init;
	int init_len;
	unsigned int fade_ms;
	unsigned int pwm;
	unsigned int last_brightness;
	bool prepared;
	bool enabled;
	bool wake_pending;
	bool awake;
	bool display_on;
	bool backlight_gate;
	int (*live_display)(struct mipi_dsi_device *dsi, int enable);
};

static int mcu_write(struct rock3c_panel *p, u8 reg, u8 value)
{
	return i2c_smbus_write_byte_data(p->mcu, reg, value);
}

static int mcu_read(struct rock3c_panel *p, u8 reg)
{
	u8 value;
	int ret = i2c_master_send(p->mcu, &reg, 1);

	if (ret != 1)
		return ret < 0 ? ret : -EIO;
	usleep_range(10000, 20000);
	ret = i2c_master_recv(p->mcu, &value, 1);
	return ret == 1 ? value : ret < 0 ? ret : -EIO;
}

static int set_pwm(struct rock3c_panel *p, unsigned int value)
{
	int ret = mcu_write(p, MCU_PWM, value);

	if (!ret)
		WRITE_ONCE(p->pwm, value);
	return ret;
}

static int fade_pwm(struct rock3c_panel *p, unsigned int target, unsigned int duration)
{
	const int start = p->pwm;
	ktime_t began = ktime_get();

	if (!duration || start == target)
		return start == target ? 0 : set_pwm(p, target);

	for (;;) {
		int elapsed = ktime_ms_delta(ktime_get(), began);
		unsigned int next;
		int ret;

		if (elapsed >= duration)
			break;
		next = DIV_ROUND_CLOSEST(start * (duration - elapsed) + target * elapsed,
					 duration);
		if (!target && !next)
			next = 1;
		if (next != p->pwm) {
			ret = set_pwm(p, next);
			if (ret)
				return ret;
		}
		msleep(min_t(unsigned int, 20, duration - elapsed));
	}

	return set_pwm(p, target);
}

static int send_dcs(struct rock3c_panel *p, const u8 *data, size_t len)
{
	ssize_t ret = mipi_dsi_dcs_write_buffer(p->dsi, data, len);

	if (ret < 0)
		dev_err(&p->dsi->dev, "DCS 0x%02x failed: %zd\n", data[0], ret);
	return ret < 0 ? ret : 0;
}

static bool valid_init_sequence(const u8 *data, int len)
{
	while (len >= 3) {
		u8 type = data[0], size = data[2];

		if (!size || size > len - 3 ||
		    (type == MIPI_DSI_DCS_SHORT_WRITE && size != 1) ||
		    (type == MIPI_DSI_DCS_SHORT_WRITE_PARAM && size != 2) ||
		    (type == MIPI_DSI_DCS_LONG_WRITE && size < 3) ||
		    (type != MIPI_DSI_DCS_SHORT_WRITE &&
		     type != MIPI_DSI_DCS_SHORT_WRITE_PARAM &&
		     type != MIPI_DSI_DCS_LONG_WRITE))
			return false;
		data += size + 3;
		len -= size + 3;
	}
	return len == 0;
}

static int init_panel(struct rock3c_panel *p)
{
	const u8 *data = p->init;
	int left = p->init_len;

	while (left) {
		int ret = send_dcs(p, data + 3, data[2]);

		if (ret)
			return ret;
		if (data[1])
			msleep(data[1]);
		left -= 3 + data[2];
		data += 3 + data[2];
	}
	p->awake = true;
	p->display_on = true;
	return 0;
}

static int set_display(struct rock3c_panel *p, bool on)
{
	const u8 cmd = on ? MIPI_DCS_SET_DISPLAY_ON : MIPI_DCS_SET_DISPLAY_OFF;
	int ret;

	if (p->display_on == on)
		return 0;
	ret = send_dcs(p, &cmd, 1);
	if (ret)
		return ret;
	p->display_on = on;
	msleep(on ? 60 : 20);
	return 0;
}

static int panel_sleep(struct rock3c_panel *p)
{
	const u8 sleep = MIPI_DCS_ENTER_SLEEP_MODE;
	int ret;

	ret = set_display(p, false);
	if (ret || !p->awake)
		return ret;
	ret = send_dcs(p, &sleep, 1);
	if (ret)
		return ret;
	p->awake = false;
	msleep(120);
	return 0;
}

static int reset_and_init_panel(struct rock3c_panel *p)
{
	int ret;

	p->awake = false;
	p->display_on = false;
	p->backlight_gate = false;
	ret = set_pwm(p, 0);
	if (ret)
		return ret;

	ret = mcu_write(p, MCU_LCD, 0x00);
	if (ret)
		return ret;
	msleep(20);
	ret = mcu_write(p, MCU_LCD, 0x10);
	if (ret)
		return ret;
	msleep(20);
	ret = mcu_write(p, MCU_LCD, 0x11);
	if (ret)
		return ret;
	msleep(60);
	ret = mcu_write(p, MCU_LCD, LCD_RESET_RELEASED);
	if (ret)
		return ret;
	msleep(60);

	return init_panel(p);
}

static int apply_brightness(struct rock3c_panel *p, unsigned int level, unsigned int fade)
{
	int ret;

	if (!level) {
		ret = fade_pwm(p, 0, fade);
		if (ret)
			return ret;
		return mcu_write(p, MCU_LCD, LCD_RESET_RELEASED);
	}

	ret = mcu_write(p, MCU_LCD, LCD_BACKLIGHT_ON);
	if (ret)
		return ret;
	return fade_pwm(p, level, fade);
}

static int apply_runtime_brightness(struct rock3c_panel *p, unsigned int level)
{
	int ret;

	if (!p->live_display)
		return apply_brightness(p, level, p->fade_ms);

	if (!level) {
		ret = fade_pwm(p, 0, p->fade_ms);
		if (ret || !p->display_on)
			return ret;
		ret = p->live_display(p->dsi, 0);
		if (!ret)
			p->display_on = false;
		return ret;
	}

	if (!p->display_on) {
		ret = p->live_display(p->dsi, 1);
		if (ret)
			return ret;
		p->display_on = true;
		msleep(60);
	}
	if (!p->backlight_gate) {
		ret = mcu_write(p, MCU_LCD, LCD_BACKLIGHT_ON);
		if (ret)
			return ret;
		p->backlight_gate = true;
	}
	return fade_pwm(p, level, p->fade_ms);
}

static void restore_backlight(struct work_struct *work)
{
	struct rock3c_panel *p = container_of(to_delayed_work(work),
					     struct rock3c_panel, wake_fade);
	int ret = 0;

	mutex_lock(&p->lock);
	p->wake_pending = false;
	if (p->prepared && p->enabled)
		ret = apply_runtime_brightness(p, backlight_get_brightness(p->backlight));
	mutex_unlock(&p->lock);
	if (ret)
		dev_err(&p->dsi->dev, "failed to restore backlight: %d\n", ret);
}

static int update_brightness(struct backlight_device *bl)
{
	struct rock3c_panel *p = bl_get_data(bl);
	int ret = 0;

	mutex_lock(&p->lock);
	if (bl->props.brightness > 0)
		WRITE_ONCE(p->last_brightness, bl->props.brightness);
	if (p->prepared && p->enabled && !p->wake_pending)
		ret = apply_runtime_brightness(p, backlight_get_brightness(bl));
	mutex_unlock(&p->lock);
	return ret;
}

static int get_actual_brightness(struct backlight_device *bl)
{
	struct rock3c_panel *p = bl_get_data(bl);

	return READ_ONCE(p->pwm);
}

static const struct backlight_ops backlight_ops = {
	.update_status = update_brightness,
	.get_brightness = get_actual_brightness,
};

static ssize_t fade_ms_show(struct device *dev, struct device_attribute *attr, char *buf)
{
	struct rock3c_panel *p = bl_get_data(to_backlight_device(dev));

	return sysfs_emit(buf, "%u\n", READ_ONCE(p->fade_ms));
}

static ssize_t fade_ms_store(struct device *dev, struct device_attribute *attr,
			     const char *buf, size_t count)
{
	struct rock3c_panel *p = bl_get_data(to_backlight_device(dev));
	unsigned int duration;
	int ret = kstrtouint(buf, 10, &duration);

	if (ret)
		return ret;
	if (duration > 60000)
		return -ERANGE;
	mutex_lock(&p->lock);
	WRITE_ONCE(p->fade_ms, duration);
	mutex_unlock(&p->lock);
	return count;
}
static DEVICE_ATTR_RW(fade_ms);

static ssize_t panel_state_show(struct device *dev, struct device_attribute *attr, char *buf)
{
	struct rock3c_panel *p = bl_get_data(to_backlight_device(dev));
	const char *state;

	mutex_lock(&p->lock);
	state = p->display_on && p->pwm ? "on" : p->awake ? "blank" : p->prepared ? "sleep" : "off";
	mutex_unlock(&p->lock);
	return sysfs_emit(buf, "%s\n", state);
}
static DEVICE_ATTR_RO(panel_state);

static ssize_t resume_brightness_show(struct device *dev, struct device_attribute *attr, char *buf)
{
	struct rock3c_panel *p = bl_get_data(to_backlight_device(dev));

	return sysfs_emit(buf, "%u\n", READ_ONCE(p->last_brightness));
}
static DEVICE_ATTR_RO(resume_brightness);

static ssize_t scanout_active_show(struct device *dev, struct device_attribute *attr, char *buf)
{
	struct rock3c_panel *p = bl_get_data(to_backlight_device(dev));

	return sysfs_emit(buf, "%u\n", READ_ONCE(p->enabled) ? 1 : 0);
}
static DEVICE_ATTR_RO(scanout_active);

static ssize_t live_dcs_enabled_show(struct device *dev, struct device_attribute *attr, char *buf)
{
	struct rock3c_panel *p = bl_get_data(to_backlight_device(dev));

	return sysfs_emit(buf, "%u\n", READ_ONCE(p->live_display) ? 1 : 0);
}
static DEVICE_ATTR_RO(live_dcs_enabled);

static struct attribute *panel_attributes[] = {
	&dev_attr_fade_ms.attr,
	&dev_attr_panel_state.attr,
	&dev_attr_resume_brightness.attr,
	&dev_attr_scanout_active.attr,
	&dev_attr_live_dcs_enabled.attr,
	NULL,
};
static const struct attribute_group panel_attribute_group = {.attrs = panel_attributes};

static int prepare_panel(struct drm_panel *panel)
{
	struct rock3c_panel *p = container_of(panel, struct rock3c_panel, panel);
	int ret;

	mutex_lock(&p->lock);
	if (p->prepared) {
		ret = 0;
		goto out;
	}
	ret = regulator_enable(p->supply);
	if (ret)
		goto out;

	ret = reset_and_init_panel(p);
	if (ret)
		goto release;
	p->prepared = true;
	goto out;

release:
	mcu_write(p, MCU_LCD, 0x00);
	regulator_disable(p->supply);
out:
	mutex_unlock(&p->lock);
	return ret;
}

static int enable_panel(struct drm_panel *panel)
{
	struct rock3c_panel *p = container_of(panel, struct rock3c_panel, panel);
	int ret = 0;

	mutex_lock(&p->lock);
	if (!p->prepared) {
		ret = -EIO;
	} else {
		p->enabled = true;
		p->wake_pending = true;
		/* Let video start before raising the backlight outside the DRM commit. */
		schedule_delayed_work(&p->wake_fade, msecs_to_jiffies(45));
	}
	mutex_unlock(&p->lock);
	return ret;
}

static int disable_panel(struct drm_panel *panel)
{
	struct rock3c_panel *p = container_of(panel, struct rock3c_panel, panel);
	int ret = 0;

	cancel_delayed_work_sync(&p->wake_fade);
	mutex_lock(&p->lock);
	p->wake_pending = false;
	if (p->prepared)
		ret = apply_brightness(p, 0, 0);
	p->backlight_gate = false;
	p->enabled = false;
	mutex_unlock(&p->lock);
	return ret;
}

static int unprepare_panel(struct drm_panel *panel)
{
	struct rock3c_panel *p = container_of(panel, struct rock3c_panel, panel);
	int ret = 0, err;

	mutex_lock(&p->lock);
	if (p->prepared) {
		ret = set_pwm(p, 0);
		err = panel_sleep(p);
		if (!ret)
			ret = err;
		err = mcu_write(p, MCU_LCD, 0x00);
		if (!ret)
			ret = err;
		err = regulator_disable(p->supply);
		if (!ret)
			ret = err;
		p->prepared = false;
		p->enabled = false;
		p->awake = false;
		p->display_on = false;
	}
	mutex_unlock(&p->lock);
	return ret;
}

static int get_panel_modes(struct drm_panel *panel, struct drm_connector *connector)
{
	struct rock3c_panel *p = container_of(panel, struct rock3c_panel, panel);
	struct drm_display_mode *mode = drm_mode_duplicate(connector->dev, &p->mode);
	static const u32 bus_format = MEDIA_BUS_FMT_RGB888_1X24;

	if (!mode)
		return -ENOMEM;
	mode->type = DRM_MODE_TYPE_DRIVER | DRM_MODE_TYPE_PREFERRED;
	drm_mode_set_name(mode);
	drm_mode_probed_add(connector, mode);
	connector->display_info.bpc = 8;
	connector->display_info.width_mm = mode->width_mm;
	connector->display_info.height_mm = mode->height_mm;
	drm_display_info_set_bus_formats(&connector->display_info, &bus_format, 1);
	drm_connector_set_panel_orientation(connector, p->orientation);
	return 1;
}

static enum drm_panel_orientation get_panel_orientation(struct drm_panel *panel)
{
	struct rock3c_panel *p = container_of(panel, struct rock3c_panel, panel);

	return p->orientation;
}

static const struct drm_panel_funcs panel_functions = {
	.prepare = prepare_panel,
	.enable = enable_panel,
	.disable = disable_panel,
	.unprepare = unprepare_panel,
	.get_modes = get_panel_modes,
	.get_orientation = get_panel_orientation,
};

static void release_live_display(void *unused)
{
	symbol_put(dw_mipi_dsi_rock3c_live_display);
}

static void bind_live_display(struct rock3c_panel *p)
{
	typeof(p->live_display) provider = symbol_get(dw_mipi_dsi_rock3c_live_display);

	if (!provider)
		return;
	if (provider(p->dsi, -1)) {
		release_live_display(NULL);
		return;
	}
	if (devm_add_action_or_reset(&p->dsi->dev, release_live_display, NULL))
		return;

	mutex_lock(&p->lock);
	p->live_display = provider;
	mutex_unlock(&p->lock);
	dev_info(&p->dsi->dev, "live DCS backlight control enabled\n");
}

static int probe_panel(struct mipi_dsi_device *dsi)
{
	struct device *dev = &dsi->dev;
	struct device_node *node = dev->of_node, *bus_node;
	struct i2c_adapter *adapter;
	struct rock3c_panel *p;
	struct backlight_properties properties = {
		.type = BACKLIGHT_RAW,
		.max_brightness = MAX_PWM,
		.brightness = 128,
		.power = FB_BLANK_UNBLANK,
	};
	u32 value, bus_flags;
	int ret;

	p = devm_kzalloc(dev, sizeof(*p), GFP_KERNEL);
	if (!p)
		return -ENOMEM;
	mutex_init(&p->lock);
	INIT_DELAYED_WORK(&p->wake_fade, restore_backlight);
	p->dsi = dsi;
	p->fade_ms = 300;
	p->last_brightness = properties.brightness;

	p->init = of_get_property(node, "panel-init-sequence", &p->init_len);
	if (!p->init || !p->init_len || !valid_init_sequence(p->init, p->init_len))
		return dev_err_probe(dev, -EINVAL, "invalid panel-init-sequence\n");
	ret = of_get_drm_display_mode(node, &p->mode, &bus_flags, OF_USE_NATIVE_MODE);
	if (ret)
		return dev_err_probe(dev, ret, "missing panel timing\n");
	if (!of_property_read_u32(node, "width-mm", &value))
		p->mode.width_mm = value;
	if (!of_property_read_u32(node, "height-mm", &value))
		p->mode.height_mm = value;
	ret = of_drm_get_panel_orientation(node, &p->orientation);
	if (ret)
		return ret;

	p->supply = devm_regulator_get(dev, "power");
	if (IS_ERR(p->supply))
		return dev_err_probe(dev, PTR_ERR(p->supply), "panel regulator unavailable\n");

	bus_node = of_parse_phandle(node, "waveshare,mcu-i2c-bus", 0);
	if (!bus_node)
		return -EINVAL;
	adapter = of_get_i2c_adapter_by_node(bus_node);
	of_node_put(bus_node);
	if (!adapter)
		return -EPROBE_DEFER;
	p->mcu = devm_i2c_new_dummy_device(dev, adapter, MCU_ADDR);
	i2c_put_adapter(adapter);
	if (IS_ERR(p->mcu))
		return dev_err_probe(dev, PTR_ERR(p->mcu), "cannot reserve screen MCU\n");

	ret = mcu_read(p, MCU_SIZE);
	if (ret != 0x65)
		return dev_err_probe(dev, ret < 0 ? ret : -ENODEV, "10.1-inch screen MCU not detected\n");
	ret = set_pwm(p, 0);
	if (ret)
		return ret;
	ret = mcu_write(p, MCU_TOUCH, 0x03);
	if (ret)
		return ret;

	p->backlight = devm_backlight_device_register(dev, "rock3c-waveshare",
						      dev, p, &backlight_ops, &properties);
	if (IS_ERR(p->backlight))
		return PTR_ERR(p->backlight);
	ret = devm_device_add_group(&p->backlight->dev, &panel_attribute_group);
	if (ret)
		return ret;
	/* Custom sysfs attributes are created after the class device add event. */
	kobject_uevent(&p->backlight->dev.kobj, KOBJ_CHANGE);

	dsi->lanes = 2;
	dsi->format = MIPI_DSI_FMT_RGB888;
	dsi->mode_flags = MIPI_DSI_MODE_VIDEO | MIPI_DSI_MODE_VIDEO_BURST |
			  MIPI_DSI_MODE_VIDEO_HSE | MIPI_DSI_MODE_LPM |
			  MIPI_DSI_CLOCK_NON_CONTINUOUS;
	drm_panel_init(&p->panel, dev, &panel_functions, DRM_MODE_CONNECTOR_DSI);
	drm_panel_add(&p->panel);
	mipi_dsi_set_drvdata(dsi, p);
	ret = mipi_dsi_attach(dsi);
	if (ret) {
		drm_panel_remove(&p->panel);
		return dev_err_probe(dev, ret, "cannot attach DSI panel\n");
	}
	bind_live_display(p);
	return 0;
}

static void shutdown_panel(struct mipi_dsi_device *dsi)
{
	struct rock3c_panel *p = mipi_dsi_get_drvdata(dsi);

	disable_panel(&p->panel);
	unprepare_panel(&p->panel);
}

static void remove_panel(struct mipi_dsi_device *dsi)
{
	struct rock3c_panel *p = mipi_dsi_get_drvdata(dsi);

	shutdown_panel(dsi);
	mipi_dsi_detach(dsi);
	drm_panel_remove(&p->panel);
}

static const struct of_device_id panel_ids[] = {
	{.compatible = "waveshare,rock3c-10.1-dsi-touch-a"},
	{}
};
MODULE_DEVICE_TABLE(of, panel_ids);

static struct mipi_dsi_driver rock3c_panel_driver = {
	.probe = probe_panel,
	.remove = remove_panel,
	.shutdown = shutdown_panel,
	.driver = {
		.name = "rock3c-waveshare-panel",
		.of_match_table = panel_ids,
	},
};
module_mipi_dsi_driver(rock3c_panel_driver);

MODULE_DESCRIPTION("Waveshare 10.1-inch DSI Touch A panel and backlight for ROCK 3C");
MODULE_LICENSE("GPL");

