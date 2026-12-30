// SPDX-License-Identifier: MIT
#include <errno.h>
#include <fcntl.h>
#include <inttypes.h>
#include <linux/i2c-dev.h>
#include <linux/i2c.h>
#include <linux/uinput.h>
#include <signal.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/file.h>
#include <sys/ioctl.h>
#include <time.h>
#include <unistd.h>

#define TOUCH_BUS "/dev/i2c-3"
#define TOUCH_ADDRESS 0x5d
#define GT_ID 0x8140
#define GT_CONFIG_SIZE 0x8048
#define GT_STATUS 0x814e
#define GT_CONTACT_SIZE 8
#define GT_MAX_CONTACTS 10
#define SLOT_COUNT 16
#define IDLE_US 10000u
#define ACTIVE_US 3000u
#define MIN_REST_US 500u

struct contact {
    bool present;
    int x;
    int y;
};

struct frame {
    struct input_event events[96];
    size_t count;
};

static volatile sig_atomic_t running = 1;

static void stop(int signal_number)
{
    (void)signal_number;
    running = 0;
}

static uint64_t monotonic_us(void)
{
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (uint64_t)t.tv_sec * 1000000 + t.tv_nsec / 1000;
}

/* Keep the original 10ms rest when idle. During a drag charge I2C reads,
 * ACK and uinput reporting to this poll. Never catch up with a burst. */
static uint64_t poll_deadline(uint64_t start, uint64_t done, bool down, bool failed)
{
    if (!down || failed)
        return done + IDLE_US;
    uint64_t due = start + ACTIVE_US;
    return due < done + MIN_REST_US ? done + MIN_REST_US : due;
}

static int sleep_until(uint64_t deadline)
{
    struct timespec t = {.tv_sec = deadline / 1000000,
                         .tv_nsec = (long)(deadline % 1000000) * 1000};
    int error;
    do {
        error = clock_nanosleep(CLOCK_MONOTONIC, TIMER_ABSTIME, &t, NULL);
    } while (error == EINTR && running);
    return error;
}

/* Optional one-shot diagnostics. A ready GT9271 packet can carry the same
 * coordinates as the previous one and therefore produce no uinput report. */
struct poll_stats {
    unsigned seconds, polls, errors, ready, reports, held, late, max_work_us;
    uint64_t start, last, work_us;
};

static unsigned stats_seconds(const char *value)
{
    if (!value || !*value)
        return 0;
    char *end;
    unsigned long n = strtoul(value, &end, 10);
    return !*end && n >= 1 && n <= 300 ? (unsigned)n : 0;
}

static void stats_finish(struct poll_stats *s, uint64_t now)
{
    if (!s->polls)
        return;
    printf("TOUCH_TIMING start_us=%" PRIu64 " span_us=%" PRIu64
           " polls=%u errors=%u ready=%u reports=%u held_intervals=%u"
           " over_16667us=%u work_us=%" PRIu64 " max_work_us=%u\n",
           s->start, now - s->start, s->polls, s->errors, s->ready, s->reports,
           s->held, s->late, s->work_us, s->max_work_us);
    fflush(stdout);
    *s = (struct poll_stats){0};
}

static void stats_poll(struct poll_stats *s, uint64_t start, uint64_t done,
                       int valid, bool reported, bool down)
{
    if (!s->polls) {
        if (!down || valid <= 0)
            return;
        s->start = start;
    }
    s->polls++;
    s->errors += valid < 0;
    s->ready += valid > 0;
    s->reports += reported;
    uint64_t work = done - start;
    s->work_us += work;
    if (work > s->max_work_us)
        s->max_work_us = work > UINT32_MAX ? UINT32_MAX : (unsigned)work;
    if (valid > 0) {
        if (down && s->last) {
            s->held++;
            s->late += done - s->last > 16667;
        }
        s->last = down ? done : 0;
    }
    if (done - s->start >= s->seconds * 1000000u)
        stats_finish(s, done);
}

static unsigned int little_u16(const uint8_t *bytes)
{
    return bytes[0] | (unsigned int)bytes[1] << 8;
}

static int transfer(int fd, struct i2c_msg *messages, unsigned int count)
{
    struct i2c_rdwr_ioctl_data request = {.msgs = messages, .nmsgs = count};
    int result = ioctl(fd, I2C_RDWR, &request);

    if (result == (int)count)
        return 0;
    if (result >= 0)
        errno = EIO;
    return -1;
}

static int read_register(int fd, uint16_t reg, uint8_t *out, uint16_t size)
{
    uint8_t address[] = {reg >> 8, reg & 0xff};
    struct i2c_msg messages[] = {
        {.addr = TOUCH_ADDRESS, .len = sizeof(address), .buf = address},
        {.addr = TOUCH_ADDRESS, .flags = I2C_M_RD, .len = size, .buf = out},
    };
    return transfer(fd, messages, 2);
}

static int clear_frame(int fd)
{
    uint8_t ack[] = {GT_STATUS >> 8, GT_STATUS & 0xff, 0};
    struct i2c_msg message = {.addr = TOUCH_ADDRESS, .len = sizeof(ack), .buf = ack};
    return transfer(fd, &message, 1);
}

static void map_position(unsigned int rotation, int width, int height,
                         int raw_x, int raw_y, struct contact *contact)
{
    if (rotation == 90) {
        contact->x = raw_y;
        contact->y = width - 1 - raw_x;
    } else if (rotation == 270) {
        contact->x = height - 1 - raw_y;
        contact->y = raw_x;
    } else {
        contact->x = raw_x;
        contact->y = raw_y;
    }
}

static int read_contacts(int fd, int width, int height, int rotation, int limit,
                         struct contact *contacts)
{
    uint8_t status;
    uint8_t records[GT_MAX_CONTACTS * GT_CONTACT_SIZE];

    if (read_register(fd, GT_STATUS, &status, 1) < 0)
        return -1;
    if (!(status & 0x80))
        return 0;

    unsigned int count = status & 0x0f;
    if (count > (unsigned int)limit)
        return clear_frame(fd) < 0 ? -1 : 0;
    if (count && read_register(fd, GT_STATUS + 1, records, count * GT_CONTACT_SIZE) < 0)
        return -1;
    if (clear_frame(fd) < 0)
        return -1;

    for (unsigned int i = 0; i < count; i++) {
        const uint8_t *record = records + i * GT_CONTACT_SIZE;
        unsigned int slot = record[0] & 0x0f;
        unsigned int x = little_u16(record + 1);
        unsigned int y = little_u16(record + 3);

        if ((record[0] & 0x80) || x >= (unsigned int)width || y >= (unsigned int)height)
            continue;

        contacts[slot].present = true;
        map_position(rotation, width, height, x, y, &contacts[slot]);
    }
    return 1;
}

static int set_axis(int fd, unsigned int code, int max)
{
    struct uinput_abs_setup axis = {.code = code, .absinfo = {.maximum = max}};
    if (ioctl(fd, UI_SET_ABSBIT, code) < 0)
        return -1;
    return ioctl(fd, UI_ABS_SETUP, &axis);
}

static int create_touchscreen(int fd, int width, int height)
{
    struct uinput_setup device = {
        .name = "Waveshare GT9271 (ROCK 3C)",
        .id = {.bustype = BUS_I2C, .product = 0x9271, .version = 1},
    };

    if (ioctl(fd, UI_SET_EVBIT, EV_KEY) < 0 ||
        ioctl(fd, UI_SET_KEYBIT, BTN_TOUCH) < 0 ||
        ioctl(fd, UI_SET_EVBIT, EV_ABS) < 0 ||
        ioctl(fd, UI_SET_PROPBIT, INPUT_PROP_DIRECT) < 0 ||
        set_axis(fd, ABS_X, width - 1) < 0 ||
        set_axis(fd, ABS_Y, height - 1) < 0 ||
        set_axis(fd, ABS_MT_SLOT, SLOT_COUNT - 1) < 0 ||
        set_axis(fd, ABS_MT_TRACKING_ID, 65535) < 0 ||
        set_axis(fd, ABS_MT_POSITION_X, width - 1) < 0 ||
        set_axis(fd, ABS_MT_POSITION_Y, height - 1) < 0 ||
        ioctl(fd, UI_DEV_SETUP, &device) < 0)
        return -1;

    return ioctl(fd, UI_DEV_CREATE);
}

static void add_event(struct frame *frame, uint16_t type, uint16_t code, int value)
{
    frame->events[frame->count++] =
        (struct input_event){.type = type, .code = code, .value = value};
}

static int report_contacts(int fd, struct contact *previous, const struct contact *contacts,
                           int *primary, unsigned int *tracking)
{
    struct frame frame = {0};
    int next_primary = *primary;

    if (next_primary >= 0 && !contacts[next_primary].present)
        next_primary = -1;
    for (int slot = 0; next_primary < 0 && slot < SLOT_COUNT; slot++)
        if (contacts[slot].present)
            next_primary = slot;

    if ((next_primary >= 0) != (*primary >= 0))
        add_event(&frame, EV_KEY, BTN_TOUCH, next_primary >= 0);

    for (int slot = 0; slot < SLOT_COUNT; slot++) {
        const struct contact *old = &previous[slot];
        const struct contact *point = &contacts[slot];

        if (old->present && !point->present) {
            add_event(&frame, EV_ABS, ABS_MT_SLOT, slot);
            add_event(&frame, EV_ABS, ABS_MT_TRACKING_ID, -1);
        } else if (point->present && (!old->present || point->x != old->x || point->y != old->y)) {
            add_event(&frame, EV_ABS, ABS_MT_SLOT, slot);
            if (!old->present)
                add_event(&frame, EV_ABS, ABS_MT_TRACKING_ID, (*tracking)++ & 65535);
            add_event(&frame, EV_ABS, ABS_MT_POSITION_X, point->x);
            add_event(&frame, EV_ABS, ABS_MT_POSITION_Y, point->y);
        }
    }

    if (next_primary >= 0 && frame.count) {
        add_event(&frame, EV_ABS, ABS_X, contacts[next_primary].x);
        add_event(&frame, EV_ABS, ABS_Y, contacts[next_primary].y);
    }
    if (frame.count) {
        add_event(&frame, EV_SYN, SYN_REPORT, 0);
        size_t bytes = frame.count * sizeof(frame.events[0]);
        ssize_t written;
        do {
            written = write(fd, frame.events, bytes);
        } while (written < 0 && errno == EINTR && running);
        if (written != (ssize_t)bytes) {
            if (written >= 0)
                errno = EIO;
            return -1;
        }
    }
    memcpy(previous, contacts, SLOT_COUNT * sizeof(*contacts));
    *primary = next_primary;
    return frame.count != 0;
}

int main(int argc, char **argv)
{
    int rotation = 90;
    if (argc > 2 || (argc == 2 && strcmp(argv[1], "90") &&
                     strcmp(argv[1], "270") && strcmp(argv[1], "0"))) {
        fprintf(stderr, "Usage: %s [90|270|0]\n", argv[0]);
        return EXIT_FAILURE;
    }
    if (argc == 2)
        rotation = atoi(argv[1]);

    int lock = open("/run/lock/qt-hmi-rock3c-touch.lock", O_CREAT | O_CLOEXEC | O_RDWR, 0600);
    if (lock < 0 || flock(lock, LOCK_EX | LOCK_NB) < 0) {
        perror("Lock GT9271 reader");
        return EXIT_FAILURE;
    }
    if (access("/sys/bus/i2c/devices/3-005d/driver", F_OK) == 0) {
        fprintf(stderr, "GT9271 already has a kernel driver\n");
        return EXIT_FAILURE;
    }

    int bus = open(TOUCH_BUS, O_RDWR | O_CLOEXEC);
    if (bus < 0) {
        perror(TOUCH_BUS);
        return EXIT_FAILURE;
    }
    uint8_t id[6], config[5];
    if (read_register(bus, GT_ID, id, sizeof(id)) < 0 ||
        read_register(bus, GT_CONFIG_SIZE, config, sizeof(config)) < 0) {
        perror("Read GT9271 (check the panel is initialized)");
        return EXIT_FAILURE;
    }
    if (memcmp(id, "9271", 4)) {
        fprintf(stderr, "I2C 3-005d did not identify as GT9271\n");
        return EXIT_FAILURE;
    }

    int width = little_u16(config);
    int height = little_u16(config + 2);
    int limit = config[4] & 0x0f;
    if (width != 800 || height != 1280 || limit < 1 || limit > GT_MAX_CONTACTS) {
        fprintf(stderr, "Unexpected GT9271 configuration: %dx%d, %d contacts\n", width, height, limit);
        return EXIT_FAILURE;
    }

    int input = open("/dev/uinput", O_WRONLY | O_CLOEXEC);
    if (input < 0) {
        perror("/dev/uinput");
        return EXIT_FAILURE;
    }
    int out_width = rotation ? height : width;
    int out_height = rotation ? width : height;
    if (create_touchscreen(input, out_width, out_height) < 0) {
        perror("Create touchscreen");
        return EXIT_FAILURE;
    }

    struct sigaction action = {.sa_handler = stop};
    sigemptyset(&action.sa_mask);
    sigaction(SIGTERM, &action, NULL);
    sigaction(SIGINT, &action, NULL);
    sigaction(SIGHUP, &action, NULL);
    printf("GT9271 ready: I2C 3-005d, %dx%d, %d touches, rotation %d\n",
           out_width, out_height, limit, rotation);
    fflush(stdout);

    struct contact previous[SLOT_COUNT] = {0};
    int primary = -1, errors = 0, result = EXIT_SUCCESS;
    unsigned int tracking = 1;
    struct poll_stats stats = {.seconds = stats_seconds(getenv("HMI_TOUCH_STATS_SECONDS"))};

    while (running) {
        uint64_t start = monotonic_us();
        struct contact contacts[SLOT_COUNT] = {0};
        int valid = read_contacts(bus, width, height, rotation, limit, contacts);
        int reported = 0;
        if (valid < 0) {
            if (++errors >= 50 && running) {
                perror("Read GT9271 frames");
                result = EXIT_FAILURE;
                break;
            }
        } else {
            errors = 0;
            if (valid)
                reported = report_contacts(input, previous, contacts, &primary, &tracking);
            if (reported < 0) {
                perror("Report touchscreen contacts");
                result = EXIT_FAILURE;
                break;
            }
        }
        uint64_t done = monotonic_us();
        if (stats.seconds)
            stats_poll(&stats, start, done, valid, reported > 0, primary >= 0);
        int err = sleep_until(poll_deadline(start, done, primary >= 0, valid < 0));
        if (err && running) {
            errno = err;
            perror("Wait for GT9271 poll");
            result = EXIT_FAILURE;
            break;
        }
    }
    if (stats.polls)
        stats_finish(&stats, monotonic_us());

    ioctl(input, UI_DEV_DESTROY);
    close(input);
    close(bus);
    close(lock);
    return result;
}

