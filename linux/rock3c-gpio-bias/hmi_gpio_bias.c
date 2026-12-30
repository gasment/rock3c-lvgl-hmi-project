// SPDX-License-Identifier: GPL-2.0
// RK3566 on Radxa 6.1.84 handles debounce but drops GPIO bias requests.
// Leave line ownership and I/O to the GPIO chardev. Only pinctrl writes bias.
#include <linux/fs.h>
#include <linux/gpio/consumer.h>
#include <linux/gpio/driver.h>
#include <linux/mfd/syscon.h>
#include <linux/miscdevice.h>
#include <linux/module.h>
#include <linux/mutex.h>
#include <linux/of.h>
#include <linux/pinctrl/consumer.h>
#include <linux/pinctrl/pinconf-generic.h>
#include <linux/regmap.h>
#include <linux/uaccess.h>

struct hmi_pull {
	__u32 gpio;
	__u32 bias; /* 0 disabled, 1 up, 2 down. Returns previous bias. */
};

#define HMI_EXCHANGE_PULL _IOWR('H', 1, struct hmi_pull)
static DEFINE_MUTEX(pull_lock);
static struct regmap *grf, *pmugrf;

/* Mirror rk3568_calc_pull_reg_and_bit and rockchip_get_pull for readback.
 * GPIO0 uses PMU_GRF. GPIO0_D3..D6 encode pull-up as 3 on RK356x.
 */
static int read_pull(unsigned int gpio)
{
	unsigned int bank = gpio / 32, val;
	unsigned int reg = bank ? 0x80 + (bank - 1) * 16 : 0x20;
	int ret;

	reg += (gpio % 32 / 8) * 4;
	ret = regmap_read(bank ? grf : pmugrf, reg, &val);
	if (ret)
		return ret;
	val = (val >> ((gpio % 8) * 2)) & 3;
	if (val == 3)
		return gpio >= 27 && gpio <= 30 ? 1 : -EOPNOTSUPP;
	return val;
}

static int set_pull(unsigned int gpio, unsigned int bias)
{
	static const enum pin_config_param params[] = {
		PIN_CONFIG_BIAS_DISABLE, PIN_CONFIG_BIAS_PULL_UP,
		PIN_CONFIG_BIAS_PULL_DOWN,
	};

	return pinctrl_gpio_set_config(gpio,
			pinconf_to_config_packed(params[bias], !!bias));
}

static int exchange_pull(struct hmi_pull *req)
{
	unsigned int gpio = req->gpio;
	struct gpio_desc *desc;
	struct gpio_chip *chip;
	const char *consumer;
	int prev, ret;

	if (gpio >= 160 || req->bias > 2)
		return -EINVAL;
	desc = gpio_to_desc(gpio);
	if (!desc)
		return -ENODEV;
	chip = gpiod_to_chip(desc);
	if (!chip || chip->base != gpio / 32 * 32 || chip->ngpio != 32)
		return -ENODEV;
	consumer = gpiochip_is_requested(chip, gpio % 32);
	if (!consumer || strcmp(consumer, "rock3c-lvgl-hmi") ||
	    gpiochip_line_is_irq(chip, gpio % 32) || gpiod_get_direction(desc) != 1)
		return -EPERM;

	prev = read_pull(gpio);
	if (prev < 0)
		return prev;
	if (prev == req->bias)
		return 0;
	ret = set_pull(gpio, req->bias);
	if (ret)
		return ret;
	if (read_pull(gpio) != req->bias) {
		set_pull(gpio, prev);
		return -EIO;
	}
	req->bias = prev;
	return 0;
}

static long hmi_ioctl(struct file *file, unsigned int cmd, unsigned long arg)
{
	void __user *ptr = (void __user *)arg;
	struct hmi_pull req;
	int ret;

	if (cmd != HMI_EXCHANGE_PULL)
		return -ENOTTY;
	if (copy_from_user(&req, ptr, sizeof(req)))
		return -EFAULT;
	mutex_lock(&pull_lock);
	ret = exchange_pull(&req);
	if (!ret && copy_to_user(ptr, &req, sizeof(req))) {
		set_pull(req.gpio, req.bias);
		ret = -EFAULT;
	}
	mutex_unlock(&pull_lock);
	return ret;
}

static const struct file_operations hmi_fops = {
	.owner = THIS_MODULE,
	.unlocked_ioctl = hmi_ioctl,
	.llseek = no_llseek,
};

static struct miscdevice hmi_bias = {
	.minor = MISC_DYNAMIC_MINOR,
	.name = "hmi_gpio_bias",
	.fops = &hmi_fops,
	.mode = 0600,
};

static int __init hmi_init(void)
{
	if (!of_machine_is_compatible("radxa,rock-3c") ||
	    !of_machine_is_compatible("rockchip,rk3566"))
		return -ENODEV;
	grf = syscon_regmap_lookup_by_compatible("rockchip,rk3568-grf");
	if (IS_ERR(grf))
		return PTR_ERR(grf);
	pmugrf = syscon_regmap_lookup_by_compatible("rockchip,rk3568-pmugrf");
	if (IS_ERR(pmugrf))
		return PTR_ERR(pmugrf);
	return misc_register(&hmi_bias);
}

static void __exit hmi_exit(void)
{
	misc_deregister(&hmi_bias);
}

module_init(hmi_init);
module_exit(hmi_exit);
MODULE_LICENSE("GPL");
MODULE_DESCRIPTION("ROCK 3C HMI input bias via pinctrl");
