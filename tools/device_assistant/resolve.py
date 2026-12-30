"""Experiment only. Return candidate IDs, never issue service calls."""
import re

NEGATIVE = re.compile(r"不|别|取消|禁止|停止执行|不用|莫|勿|无需|不要|无需")
COMPLEX = re.compile(r"如果|假如|假设|再|之后|同时|然后|顺便|并|和|以及|分钟|小时|明天|定时|所有|全部|都|等到|到时候|先|但是|改成|除外|一会")
ASK = re.compile(r"吗|是否|有没有|没[有呀啊呢？?。]?$|多少|什么|几度|多高|多大|查|显示|看看|[？?]|告诉我|是不是|开着没")
ON = re.compile(r"打开|开启|开一下|开了|开个|点亮|亮起来|通电|接通|启动|转起来|开灯|开$")
OFF = re.compile(r"关掉|关闭|关一下|关了|关上|关灯|关$|熄|断.{0,1}电|停[止下了]|切断")
NUMBER = r"(\d+(?:\.\d+)?|[零一二三四五六七八九十百两]+)"
TEMP = re.compile(NUMBER + r"\s*(?:摄氏度|度|℃|°[cC])")
BRIGHT = re.compile(r"百分之" + NUMBER + "|" + NUMBER + r"\s*[%％]")
FLOOR = re.compile(r"([一二三四五六七八九两\d]+)(?:楼|层|[fF])")


def num(s):
    if s == "一百":
        return 100
    if re.fullmatch(r"\d+(?:\.\d+)?", s):
        return float(s)
    digits = "零一二三四五六七八九"
    s = s.replace("两", "二")
    if s in list(digits):
        return digits.index(s)
    if re.fullmatch("[一二三四五六七八九]?十[一二三四五六七八九]?", s):
        a, b = s.split("十")
        return (digits.index(a) if a else 1)*10 + (digits.index(b) if b else 0)
    return None


def resolve(text, scores, devices):
    # Read-only query takes precedence over control words. With no session,
    # pronouns, negations and compound commands cannot authorize operations.
    if NEGATIVE.search(text) or COMPLEX.search(text):
        return None
    param = None
    if ASK.search(text):
        action = "query"
    else:
        matches = [(key, m) for key, regex in (("on", ON), ("off", OFF),
                    ("set_temperature", TEMP), ("set_brightness", BRIGHT)) for m in regex.finditer(text)]
        if len(matches) != 1:
            return None
        action, match = matches[0]
        if action.startswith("set_"):
            if re.search("降|升|低|高|加|减|[-+负]", text):
                return None
            param = num(next(v for v in match.groups() if v))
            if param is None or not (0 <= param <= 100):
                return None
    # Reject an unsupported best candidate rather than silently substituting
    # an unrelated device. Scores/gaps are illustrative, not probabilities.
    top, score = scores[0]
    if score < .65 or score - scores[1][1] < .03:
        return None
    device = devices[top]
    floor = FLOOR.search(text)
    if floor:
        actual = FLOOR.search(device["name"])
        if not actual or num(actual[1]) != num(floor[1]):
            return None
    if action != "query" and device["domain"] not in ("light", "climate", "fan", "switch"):
        return None
    if action == "set_temperature" and device["domain"] != "climate":
        return None
    if action == "set_brightness" and device["domain"] != "light":
        return None
    if action == "query" and re.search("温度|多少度|几度|湿度", text):
        metric = "湿度" if "湿度" in text else "温度"
        if metric not in device["name"] and device["domain"] != "climate":
            return None
    return dict(device=top, intent=action, value=param)
