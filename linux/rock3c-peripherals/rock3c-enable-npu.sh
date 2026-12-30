#!/bin/bash
# Append NPU support to the deployed ROCK 3C DSI tree. No service or reboot calls.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
exec /usr/bin/python3 -I - "${1:-check}" <<'PY'
import fcntl
import hashlib
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

boot = Path('/boot/extlinux/extlinux.conf')
state = Path('/var/lib/rock3c-display')
kernel = os.uname().release
dtbdir = Path('/usr/lib/linux-image-' + kernel) / 'rockchip'
action = sys.argv[1]
profile = 'rock3c-dsi'
fallback = 'rock3c-dsi-no-npu'
overlay_hash = 'eaa5417c6452c5b6c7137dc6c9bf864e7da5b6903b6c570b3c86e1410e4be3f9'
npu, mmu, bus = '/npu@fde40000', '/iommu@fde4b000', '/bus-npu'
pool = '/reserved-memory/rknpu'

def require(ok, message):
    if not ok:
        sys.exit('错误：' + message)

def digest(data):
    return hashlib.sha256(data).hexdigest()

def field(tree, node, prop, kind='s'):
    return subprocess.check_output(['fdtget','-t',kind,tree,node,prop], text=True).strip()

def handle(tree, node):
    return field(tree, node, 'phandle', 'x')

def ref(tree, name):
    return handle(tree, field(tree, '/__symbols__', name))

def canonical(tree):
    return subprocess.check_output(['dtc','-q','-s','-I','dtb','-O','dts',tree])

def generate(base, work):
    # Pin the Radxa RK356X overlay distributed with this board/kernel.
    overlay = Path('/var/lib/dkms/radxa-overlays/0.1.27') / kernel / 'aarch64/module/arch/arm64/boot/dts/rockchip/overlays/rk3568-npu-enable.dtbo'
    data = overlay.read_bytes()
    require(digest(data) == overlay_hash, 'Radxa NPU 覆盖文件不匹配，需重新审核。')
    local = work/'enable.dtbo'
    local.write_bytes(data)
    require('radxa,rock-3c' in field(local, '/metadata', 'compatible').split(), '覆盖文件不适配 ROCK 3C')
    require('radxa,rock-3c' in field(base, '/', 'compatible').split(), 'DTB 型号不匹配')
    panel = '/dsi@fe070000/panel@0'
    require(field(base, panel, 'compatible') == 'waveshare,rock3c-10.1-dsi-touch-a' and
            field(base, panel, 'waveshare,mcu-i2c-bus', 'x') == ref(base, 'i2c3'), 'DSI 面板或 I2C3 配置不符')
    labels = ['i2c3']
    if '-i2c4-uart4' in base.name:
        labels += ['i2c4','uart4']
    if '-max98357a' in base.name:
        labels.append('i2s3_2ch')
        require(field(base, '/max98357a-sound', 'simple-audio-card,name') == 'MAX98357A', '声卡配置不符')
    for label in labels:
        require(field(base, field(base, '/__symbols__', label), 'status') == 'okay', label + ' 未启用')
    for node in (bus,npu,mmu):
        require(field(base, node, 'status') == 'disabled', node + ' 已有其他配置')
    new = work/'merged.dtb'
    subprocess.run(['fdtoverlay','-i',base,'-o',new,local], check=True)
    require(field(new, npu, 'iommus','x') == handle(new,mmu) and
            field(new, npu, 'rknpu-supply','x') == ref(new,'vdd_npu') and
            field(new, npu, 'memory-region','x') == handle(new,pool) and
            field(new, bus, 'bus-supply','x') == ref(new,'vdd_logic') and
            field(new, bus, 'pvtm-supply','x') == ref(new,'vdd_cpu') and
            field(new, '/__symbols__', 'rknpu_reserved') == pool and
            field(new, pool, 'compatible') == 'shared-dma-pool' and
            field(new, pool, 'size','x') == '0 8000000' and
            field(new, pool, 'alignment','x') == '0 1000' and
            all(field(new,pool,p,'x') == '' for p in ('inactive','reusable')), '供电、MMU 或内存池校验失败')
    # Reverse only the approved changes in a scratch copy; compare the entire tree.
    undo = work/'undo.dtb'
    undo.write_bytes(new.read_bytes())
    for node in (bus,npu,mmu):
        require(field(new,node,'status') == 'okay', node + ' 没有启用')
        subprocess.run(['fdtput','-t','s',undo,node,'status','disabled'],check=True)
    for node, prop in [(bus,'bus-supply'),(bus,'pvtm-supply'),(npu,'memory-region'),('/__symbols__','rknpu_reserved')]:
        subprocess.run(['fdtput','-d',undo,node,prop],check=True)
    subprocess.run(['fdtput','-r',undo,pool],check=True)
    require(canonical(undo) == canonical(base), '存在超出 NPU 范围的设备树差异')
    return new.read_bytes()

def store(path, data, replace=False):
    if not replace and (path.exists() or path.is_symlink()):
        require(not path.is_symlink() and path.read_bytes() == data, '现有文件不同，拒绝覆盖 ' + str(path))
        return
    tmp = None
    try:
        with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
            tmp = Path(f.name)
            f.write(data)
            f.flush()
            os.fchmod(f.fileno(), 0o644)
            os.fsync(f.fileno())
        if replace:
            os.replace(tmp,path)
        else:
            os.link(tmp,path)
        fd = os.open(path.parent, os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if tmp:
            tmp.unlink(missing_ok=True)

def plan(text):
    require(re.findall(r'(?im)^default[ \t]+(\S+)[ \t]*$',text) == [profile], '默认项必须是 rock3c-dsi')
    blocks = re.split(r'(?im)(?=^label[ \t]+)',text)
    entries = {}
    for idx, block in enumerate(blocks[1:],1):
        label = block.split()[1]
        require(label not in entries, '重复启动标签 ' + label)
        entries[label] = idx
    require(profile in entries and 'rock3c-dsi-stock' in entries, '缺少 DSI 或备用启动项')
    idx = entries[profile]
    block = blocks[idx]
    require('    menu label ROCK 3C DSI\n' in block and 'rock3c_output=dsi' in block and
            'dw_mipi_dsi.qt_hmi_live_dcs=1' in block and
            '    linux /boot/vmlinuz-' + kernel + '-rock3c-dsi\n' in block, '不是预期的正式 DSI 内核配置')
    refs = re.findall(r'(?im)^[ \t]*(?:fdt\S*|devicetree\S*)[ \t]+(.+)$',block)
    require(len(refs) == 1 and '    fdt ' + refs[0] + '\n' in block, '必须只有一条直接引用的 FDT')
    active = Path(refs[0])
    require(active.parent == dtbdir and re.fullmatch(r'rk3566-rock-3c-system-dsi(?:-i2c4-uart4)?(?:-max98357a)?(?:-npu)?\.dtb',active.name), '不支持的设备树路径')
    base = active.with_name(active.stem.removesuffix('-npu') + '.dtb')
    target = base.with_name(base.stem + '-npu.dtb')
    require(base.is_file() and not base.is_symlink(), '缺少原版设备树')
    before = block.replace(str(active), str(base), 1)
    after = before.replace(str(base), str(target), 1)
    rescue = before.replace('label '+profile+'\n','label '+fallback+'\n',1).replace('menu label ROCK 3C DSI\n','menu label ROCK 3C DSI (without NPU)\n',1)
    if active == target:
        require(entries.get(fallback) == idx+1 and blocks[idx+1] == rescue, '回退项与当前配置不匹配')
        del blocks[idx+1]
    else:
        require(fallback not in entries, '已存在同名回退项')
    blocks[idx] = before
    old = ''.join(blocks).encode()
    blocks[idx] = after + rescue
    return base,target,active,old,''.join(blocks).encode()

require(action in ('check','apply','restore'), '用法：rock3c-enable-npu.sh [check|apply|restore]')
require(b'radxa,rock-3c' in Path('/proc/device-tree/compatible').read_bytes().split(b'\0'), '需要 ROCK 3C')
if action != 'check':
    require(os.geteuid() == 0, '请使用 sudo')
    lock = (state/'config.lock').open('a')
    fcntl.flock(lock, fcntl.LOCK_EX)
require(boot.is_file() and not boot.is_symlink(), '启动文件类型不符')
current = boot.read_bytes()
base,target,active,old,new = plan(current.decode())
require(current == (new if active == target else old), '启动文件不可无损还原')
require(plan(new.decode()) == (base,target,target,old,new), '回退检查失败')
backup = state/('extlinux.before-npu.' + digest(old)[:16] + '.conf')
print('原树',base,digest(base.read_bytes()))
print('当前启动配置',active)
print('运行中 NPU',Path('/proc/device-tree/npu@fde40000/status').read_text().rstrip('\0'))
if action == 'restore':
    if active == base:
        print('当前已为原树。')
        sys.exit(0)
    require(backup.is_file() and backup.read_bytes() == old, '原配置备份不一致，停止恢复')
    require(boot.read_bytes() == current, '启动配置已改变')
    store(boot,old,True)
    print('已恢复原启动配置，下次重启生效。')
else:
    with tempfile.TemporaryDirectory() as work:
        result = generate(base,Path(work))
    print('仅 NPU 相关差异，完整设备树比对通过。目标',target,digest(result))
    if target.exists() or target.is_symlink() or active == target:
        require(not target.is_symlink() and target.read_bytes() == result, '已有 NPU DTB 内容不匹配')
    if active == target:
        require(backup.read_bytes() == old, '回退备份不一致')
        print('已配置，回退启动项',fallback)
    elif action == 'apply':
        store(backup,old)
        store(target,result)
        require(target.read_bytes() == result and backup.read_bytes() == old and boot.read_bytes() == current, '切换前复核失败')
        store(boot,new,True)
        print('已设置下次启动，回退启动项',fallback,'原配置',backup)
    else:
        print('预检完成，未修改启动配置。')
PY
