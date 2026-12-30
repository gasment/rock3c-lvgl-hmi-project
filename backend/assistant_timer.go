package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func timerSeconds(value any) int {
	parts := strings.Split(fmt.Sprint(value), ":")
	if len(parts) != 3 {
		return -1
	}
	n := 0
	for i, v := range parts {
		digit, err := strconv.ParseUint(v, 10, 24)
		if err != nil || (i > 0 && digit >= 60) {
			return -1
		}
		n = n*60 + int(digit)
	}
	return n
}

func timerClock(seconds int) string {
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

func assistantTimerState(v entity, now time.Time) string {
	left := -1
	state := ""
	switch v.State {
	case "idle":
		return "未计时"
	case "active":
		state = "倒计时中"
		if end, err := time.Parse(time.RFC3339Nano, fmt.Sprint(v.Attributes["finishes_at"])); err == nil {
			left = max(0, int(math.Ceil(end.Sub(now).Seconds())))
		}
	case "paused":
		state = "已暂停"
		left = timerSeconds(v.Attributes["remaining"])
	default:
		return "未知"
	}
	if left >= 0 {
		state += "，剩余 " + timerClock(left)
	}
	return state
}

func assistantTimerPlan(name string, v entity, intent string, n float64) (assistantPlan, error) {
	p := assistantPlan{intent: intent, value: n, timerState: fmt.Sprint(v.State), timerEnd: fmt.Sprint(v.Attributes["finishes_at"]), timerDuration: fmt.Sprint(v.Attributes["duration"])}
	if !finite(n) || n < 0 || n > 86400 || math.Trunc(n) != n || intent != "timer_start" && n != 0 {
		return assistantPlan{}, errors.New("定时器时长应为 1 秒至 24 小时")
	}
	if p.timerState != "active" && p.timerState != "paused" && p.timerState != "idle" {
		return assistantPlan{}, errors.New("无法确认定时器状态")
	}
	switch intent {
	case "timer_start":
		p.service = "timer.start"
		p.description = "启动" + name
		if v.State == "active" {
			p.description = "重新启动" + name
		}
		if n > 0 {
			p.data = object{"duration": timerClock(int(n))}
			p.description += "，时长 " + timerClock(int(n))
		} else if v.State == "paused" {
			p.description = "继续" + name
		} else if timerSeconds(v.Attributes["duration"]) <= 0 {
			return assistantPlan{}, errors.New("定时器没有有效时长，请明确指定时长")
		} else {
			p.description += "，时长 " + p.timerDuration
		}
	case "timer_pause":
		if v.State != "active" {
			return assistantPlan{}, errors.New("仅运行中的定时器可以暂停")
		}
		p.service, p.description = "timer.pause", "暂停"+name
	case "timer_resume":
		if v.State != "paused" {
			return assistantPlan{}, errors.New("仅暂停中的定时器可以继续")
		}
		p.service, p.description = "timer.start", "继续"+name
	case "timer_cancel":
		if v.State == "idle" {
			return assistantPlan{}, errors.New("该定时器没有运行中的任务")
		}
		p.service, p.description = "timer.cancel", "取消"+name
	default:
		return assistantPlan{}, errors.New("不支持此定时器操作")
	}
	return p, nil
}
