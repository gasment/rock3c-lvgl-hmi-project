"""Generate declarative test inputs only. No device-specific renderer code."""
from pathlib import Path
import sys

layers = int(sys.argv[1]) if len(sys.argv) > 1 else 0
assert layers in (0,1,2)
out = []
def element(name,x,y,css="",text="",cls="",attrs="",tag="div",start=False):
    style=f"left:{x}px;top:{y}px;"+css
    out.append(f'<{tag} id="{name}" class="{cls}" style="{style}" {attrs}>{text}'+("" if start else f"</{tag}>"))
def label(name,x,y,text,color):
    element(name,x,y,"color:#"+color,text,tag="span")
def signal(name,x,y,level,color):
    for j in range(5):
        h=3+3*j+(level//11+j*3)%7
        fill=color if j*20<level else "455568"
        element(f"{name}-{j}",x+8*j,y-h,f"height:{h}px;background:#{fill}",cls="signal")
def live(i,x,y,color,kind="digits",w=24,h=15):
    key=f"metric{i}"
    prefix="" if kind=="digits" else f"width:{w}px;height:{h}px;"
    element(key if kind=="digits" else kind+key,x,y,prefix+"color:#"+color,cls=kind,
            attrs=f'data-widget="{kind}" data-source="{key}"',tag="output")
element("canvas",0,0)
element("title",170,26,text="STATUS  /  ROCK 3C",tag="span")
element("summary",170,54,text="power &amp; system overview",tag="span")
for i,title in enumerate(["POWER","SYSTEM"]):
    element(f"nav{i}",720+170*i,24,text=title,cls="nav",attrs=f'data-show="{i+1}"',tag="button")
element("power",40,110,cls="view",attrs='data-widget="view" data-view="1"',start=True)
label("pt",24,18,"POWER","f2f7ff")
label("pd",24,44,"input / output rail","7286a3")
colors="2f81f7 3fb950 d29922 db6d28 a371f7 39c5cf".split()
for i in range(30):
    x,y,k=24+i%6*194,78+i//6*100,i%4
    color=colors[i%6]
    level=35+i*7%60
    bg=["18384a","2b304e","1c413a","392d43"][k]
    element(f"card{i}",x,y,f"background:#{bg};border:{2 if k==1 else 1}px solid #{color};border-radius:{22 if k==2 else 9}px",cls="power",start=True)
    label(f"rail{i}",10,8,"MAIN 12V 5V 3V3 USB FAN AUX1 AUX2 AUX3 AUX4 AUX5 AUX6".split()[i%12],"b7dbec")
    if k==1:signal(f"sig{i}",125,74,level,color)
    if k==2:
        element(f"chip{i}",127,24,f"width:44px;background:#{color}99",cls="pill",start=True)
        label(f"chiplabel{i}",7,4,"LIVE" if level>55 else "IDLE","ffffff")
        out.append("</div>")
    out.append("</div>")
    live(i,x+10,y+28,"f5fbff")
    if k==0:live(i,x+128,y+12,color,"ring",43,43)
    if k==3:live(i,x+10,y+69,color,"gauge",162,10)
label("main",1030,30,"MAIN","f2f7ff")
element("mainring",1095,16,"width:52px;height:52px;color:#2f81f7",attrs='data-widget="ring" data-source="metric0"')
out.append("</div>")
element("system",40,110,cls="view",attrs='data-widget="view" data-view="2"',start=True)
label("st",24,18,"SYSTEM","f2f7ff")
label("sd",24,44,"kernel / services / thermal","7286a3")
colors="2f81f7 3fb950 a371f7 d29922 db6d28 39c5cf 2f81f7 7286a3".split()
for i in range(32):
    x,y,k=24+i//8*291,84+i%8*62,(i//8+i)%4
    level=25+i*11%70
    color=colors[i%8]
    bg=["202d3a","36312c","282938b2","173639"][k]
    element(f"row{i}",x,y,f"background:#{bg};border:{2 if k==3 else 1}px solid #2a3850;border-radius:{4 if k==0 else 14}px",cls="row",start=True)
    element(f"mark{i}",8,7,f"width:3px;height:36px;background:#{color};border-radius:2px")
    label(f"sensor{i}",17,7,"CPU MEM GPU THERMAL STORAGE NETWORK SERVICES UPTIME".split()[i%8],"d2d8d9")
    if k==1:signal(f"sys{i}",217,39,level,color)
    if k==2:
        element(f"pill{i}",209,13,f"width:58px;background:#{color}7f",cls="pill",start=True)
        label(f"pilllabel{i}",5,4,"ACTIVE" if level>55 else "READY","ffffff")
        out.append("</div>")
    out.append("</div>")
    live(i+32,x+17,y+28,"ffffff")
    if k==0:live(i+32,x+107,y+21,color,"gauge",158,10)
    if k==3:live(i+32,x+218,y+7,color,"ring",38,38)
for i in range(4):
    x,y=930+i%2*120,18+i//2*30
    element(f"badge{i}",x,y,"background:#"+colors[i],cls="badge")
    label(f"badgeLabel{i}",x+10,y+4,"NOMINAL","ffffff")
out.append("</div>")
for i,color in enumerate(["1f6feb","2ea043","bf8700","cf222e"]):
    x,y=12 if i%2==0 else 1148,12 if i<2 else 716
    for j in range(layers):
        element(f"shadow{i}-{j}",x,y,cls="extra" if not j else "extra second")
    element(f"corner{i}",x,y,"background:#"+color,["TL","TR","BL","BR"][i],cls="corner",tag="button")
label("hint",170,772,"tap corners to calibrate touch","61718d")
Path(__file__).with_name(f"status-{layers}.html").write_text("\n".join(out)+"\n")
