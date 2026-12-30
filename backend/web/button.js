"use strict";

widgetAdapters.set("button", {
  handlesGestures: true,
  valueChangedAction: true,
  noFont: true,
  ownImage: true,
  partEditor: true,
  mount: widgetAdapters.get("buttonmatrix").mount,
  changeField(n,key,value) {
    if(key!=="line" || value!=="")return false;
    patch(n,{line:"","styles.line":"","layout_item.line":""});
    return true;
  },
  inspect({n,c,section,field,container,imageIDs}) {
    section("按钮内容");
    for(const [name,title] of matrixTexts) {
      const value=c[name];
      const select=el("select",el("label",container(),title+"来源"));
      select.name=name+"_source";
      const sources={static:"静态文本",entity:"实体",template:"JS 模板",css:"CSS 变量",carousel:"消息轮播"};
      for(const [key,label] of Object.entries(sources))el("option",select,label).value=key;
      const raw=String(value??"").trim();
      select.value=value?.carousel?"carousel":value && typeof value==="object"?"entity":raw.startsWith("[[[")?"template":raw.startsWith("var(")?"css":"static";
      select.onchange=()=>change(()=>patch(n,{[name]:{
        carousel:TextCarousel.initial(),static:title,entity:{entity:c.entity || "panel.theme_current"},
        template:'[[[ return "' + title + '"; ]]]',css:"var(--button-text, "+title+")"
      }[select.value]}));
      if(select.value==="carousel")TextCarousel.inspect(n,name,value.carousel,container());
      else if(select.value==="entity"){
        field(name+".entity",title+"实体");
        field(name+".path","读取路径","entity.state");
      } else field(name,title,"","multiline",true);
    }
    field("line","线条 · direction / length 或 points","","yaml",true);
    el("small",container(),"如 {direction: horizontal, length: 80}，或 {points: [{x: 0, y: 8}, {x: 24, y: 0}]}。");
    const pick=el("select",el("label",container(),"图像资源"));
    pick.name="image.src";
    el("option",pick,"无图像").value="";
    for(const id of imageIDs)el("option",pick,id).value=id;
    if(c.image && !imageIDs.includes(c.image.src))
      el("option",pick,"动态或自定义").value=":dynamic";
    pick.value=c.image ? (imageIDs.includes(c.image.src)?c.image.src:":dynamic") : "";
    pick.onchange=()=>{
      if(pick.value===":dynamic")return;
      change(()=>patch(n,pick.value?{image:{...c.image,src:pick.value}}:
        {image:"","styles.image":"","layout_item.image":""}));
    };
    if(c.image){
      for(const key of ["width","height"]){
        const size=field("image."+key,key==="width"?"图宽 px":"图高 px",32,"number");
        size.min=1;size.max=4096;
      }
      field("image.fit","适配","contain",["contain","cover","fill","none","scale-down"]);
      field("image.states","状态资源 ID",{},"yaml",true);
      field("image.animation","动图播放",{},"yaml",true);
    }
    section("按钮状态");
    for(const [key,title] of [["checkable","可选中"],["checked","选中"],["disabled","禁用"]]){
      const dynamic=c[key]!=null && typeof c[key]!=="boolean";
      field(key,title,false,dynamic?"yaml":"checkbox",dynamic);
    }
    inspectOptimistic(n,c,field);
    section("键内布局");
    field("styles.layout","Flex / Grid",{display:"flex",gap:"8px"},"yaml",true);
    field("layout_item","元素定位与顺序",{},"yaml",true);
    section("分状态样式");
    el("small",container(),"按钮本体宽高过渡写在 style.transition。各部件 default 下可写颜色过渡，如 background-color 200ms ease-out。图片和动图切换用 background-image，静态 SVG 着色用 image-color。");
    if(c.image) el("small",container(),"静态 SVG 在 image 各状态下用 image-color 着色，none 恢复原图。");
    el("small",container(),matrixLoopHelp);
    el("small",container(),matrixTextList+" 各状态可用 white-space、text-overflow、overflow-wrap。 图文与线条可直接设置 background-color、border、border-radius、padding、box-shadow 和宽高限制（px）。");
    for(const [key,title] of [["container","按钮"],["image","图像"],["line","线条"],...matrixTexts]){
      if(key==="image" && !c.image)continue;
      field("styles."+key,title+" · "+key,{},"yaml",true);
    }
  }
});
