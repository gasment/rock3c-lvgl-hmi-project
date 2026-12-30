# ROCK 3C 触摸录制与漏刷定位 R0～R3

独立 Python 3.10+ 工具，使用标准库。在 ROCK 3C 上用有权限的账号运行单文件 [touchtrace.py](touchtrace.py)。不纳入 deb，不修改服务、触控映射或系统全局追踪参数。分析和预演可在开发机完成。

## R0 录制

1. 先确认允许录制的页面与时长，亮屏、进入起始页并松手。不要录制密码、PIN 或敏感操作，坐标有可能还原输入。录制目录仅允许当前用户访问，使用新的输出路径。
2. 下面第一条命令会同步启动一次 LVGL 性能诊断，时长沿用当前设置，覆盖上次内存结果。第二条只做触摸与 DRM 旁路采样，两条任选一条。纯触摸测试还可在第二条加 `--touch-only`。
3. 出现 `READY` 后按平时习惯操作，结束前松手。出现 `SAVED` 后取回整个目录。如需精确的活动帧判断，在下一次采集或重启服务前，从已登录的管理端「LVGL性能诊断」导出同轮 CSV。面板本地接口只提供汇总，不能获取管理端逐帧记录。

```sh
python3 touchtrace.py record --page device --perf --out /tmp/touch-A
python3 touchtrace.py record --page device --seconds 60 --out /tmp/touch-B
```

录制从 LVGL 正在使用的唯一触摸设备读取 Linux 64 位 Type B 原始事件。单独的文件描述符使用 CLOCK_MONOTONIC，不独占设备。内存上限 16 MiB，限时 1～600 秒。仅在采样后写入原始事件、初始槽位及坐标、页面标记、版本、布局和手势摘要、亮度、单独 tracefs 实例的 DRM 数据与统计。读到 SYN_DROPPED、损坏记录或追踪溢出时拒绝相应分析。跨越末尾的未完成手势保留在原始文件，回放时跳过。

## R1 预演与回放

```sh
python3 touchtrace.py replay /tmp/touch-A
python3 touchtrace.py replay /tmp/touch-A --speed 1.5 --loops 3 --range 2 6
python3 touchtrace.py replay /tmp/touch-A --clip analysis/miss-10141815.json
```

默认预演仅输出原始坐标边界和计划，不访问设备。倍速 0.25～4，循环 1～100 次，总长最多 600 秒。时间段单位为相对录制起点的秒。片段索引依赖原录制目录并校验摘要。截取时扩展到完整触点组。时间表使用绝对单调时钟，保留录制开头的等待及触点间隔。回放会补齐每个新触点的两个坐标轴。

**实际注入会触发正式 Action。** 仅对已审查的操作、确认的初始页面和已获授权的范围执行。确认所有循环能回到相同起始状态，排除设备写入、重启等操作。页面标记由操作者提供，工具不能读取当前业务页面，也不会自动恢复页面或 HA 状态。片段的起始页可能与整段不同。

在已审核的预演命令后追加 `--inject --page 起始页 --region X1 Y1 X2 Y2 --out 新目录`。范围使用触摸原生坐标，按最小 X、最小 Y、最大 X、最大 Y 填写。默认同步采集 DRM，需要内置诊断时加 `--perf` 并确保设置时长足够。屏幕亮度、设备、布局和手势摘要、区域都会检查。不要同时手动操作。发生异常尽力释放活动触点。回放记录包含每份报告的计划时间、实际写入时间、偏差及读回轨迹验证。若切换页面与预期不一致、外部状态变化或偏差过大，放弃本轮对比。

## R2～R3 关联与截取

```sh
python3 touchtrace.py analyze /tmp/touch-A --csv performance.csv --out analysis
python3 touchtrace.py analyze /tmp/touch-B --before 2 --after 1 --out candidates
```

- `contacts.csv`、`reports.csv` 与 `frames.csv` 使用同一单调时钟，时间单位 µs。按同一 DRM 序号计算内核时间与 CSV 相对时间的差，要求至少两个匹配点、全部采样帧能匹配、偏差不超过 2 µs。仅在前帧要求连续刷新且没有丢包间隙时，按 32 位序号差核对漏刷。
- `summary.json` 汇总活动帧率、漏刷、丢包和可用的回放时序。存在 dropped 时只覆盖实际接收到的样本。没有性能 CSV 时仅标记 candidate，含静止或主动降频间隔，不据此宣称漏刷或零漏刷。
- `incidents.csv` 记录首次缺失刷新的序号、时刻、距前次按下和松手的时差，以及下一帧渲染耗时。无内核刷新时刻时按两端插值并标记 estimated。时间相关不代表因果。进一步定位 GC、调度竞争和 GPU 等待需要在回放时单独追踪。
- 默认截取问题间隔前 1.5 秒、后 0.5 秒。存在完整手势时生成 `miss-序号.json` 或 `candidate-序号.json`，可供 `--clip` 回放。没有完整手势时仅记入表格。

## 离线回归

在项目根目录运行 `python3 -B -m unittest discover -s tools/touchtrace -v`。
