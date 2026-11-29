#!/usr/bin/env bash
# Generate all restyled reference images with magpie (sequential; edits last because they need new base images).
P="D:/ProgrammingProjects/nex_drama/short-drama-workbench/漫剧/作品/九月的麦浪"
T=/d/ProgrammingProjects/nex_drama/tools-magpie
gen(){ echo "== $1"; python -I -X utf8 $T/gen_image.py --project "$P" --asset "$1" --prompt-file "$2.prompt.txt" --out "$2.png" --size "$3" --timeout 360 2>&1 | tail -2; }
edit(){ echo "== $1"; python -I -X utf8 $T/gen_edit.py --project "$P" --asset "$1" --base "$2" --prompt-file "$3.prompt.txt" --out "$3.png" --size "$4" --timeout 360 2>&1 | tail -2; }
gen C00001-A 角色/C00001-A-农民贝雷帽 1024x1536
gen C00002-A 角色/C00002-A-男孩-阴天版 1024x1536
gen S00001 场景/S00001-阴天麦田平原 1536x1024
gen S00006 场景/S00006-麦田土路逃难人群 1536x1024
gen P00001 道具/P00001-履带战车队-阴天版 1536x1024
gen S00005 场景/S00005-贴地履带视角-横版 1536x1024
gen P00002 道具/P00002-机群-阴天版 1536x1024
gen S00002 场景/S00002-被碾过的麦田-阴天版 1536x1024
gen S00004 场景/S00004-陶土水壶-阴天版 1536x1024
edit C00001-B 角色/C00001-A-农民贝雷帽.png 角色/C00001-B-农民无帽 1024x1536
edit Clip00008-首帧 角色/C00002-A-男孩-阴天版.png 单集制作/EP001/首帧/Clip00008-仰拍男孩首帧-横版 1536x1024
echo "ALL_IMAGES_DONE"
