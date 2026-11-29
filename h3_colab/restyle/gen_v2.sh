#!/usr/bin/env bash
P="D:/ProgrammingProjects/nex_drama/short-drama-workbench/漫剧/作品/九月的麦浪"
T=/d/ProgrammingProjects/nex_drama/tools-magpie
gen(){ echo "== $1"; python -I -X utf8 $T/gen_image.py --project "$P" --asset "$1" --prompt-file "$2.prompt.txt" --out "$2.png" --size "$3" --timeout 360 2>&1 | tail -2; }
edit(){ echo "== $1"; python -I -X utf8 $T/gen_edit.py --project "$P" --asset "$1" --base "$2" --prompt-file "$3.prompt.txt" --out "$3.png" --size "$4" --timeout 360 2>&1 | tail -2; }
gen P00002 道具/P00002-机群-阴天版-v2 1536x1024
gen S00006 场景/S00006-麦田土路逃难人群-v2 1536x1024
gen P00001 道具/P00001-履带战车队-阴天版-v2 1536x1024
gen S00005 场景/S00005-麦田战车远景-首帧 1536x1024
edit Clip00008-首帧 角色/C00002-A-男孩-阴天版.png 单集制作/EP001/首帧/Clip00008-男孩远景首帧-v2 1536x1024
echo ALL_V2_DONE
