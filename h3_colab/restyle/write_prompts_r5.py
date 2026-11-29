# Writes all 9 H3 video prompts for 《九月的麦浪》 EP001 (landscape, overcast, crowds).
# Round 5 (2026-11-29): continuity pass. One shared geography/direction/state bible,
# written into every prompt explicitly (the model never sees the other clips):
#   - Direction: the threat comes from the RIGHT of frame (west). Tanks, the refugee cart,
#     the villagers and the planes all travel RIGHT -> LEFT. People looking at the threat look right;
#     people watching something leave look left.
#   - The hill: the same bare gentle long slope everywhere (matches S00005): crest line is a low arc
#     across the frame, slope covered in green-gold wheat. Empty in 03, revealed in 04, seen from below in 01.
#   - Farmer state: black beret 02-07 shot 1; beret blown off (to frame left) in 07 shot 2; no beret 08-09.
#   - Props: farmer holds the sickle and the boy a wheat sheaf in 02-03; 04 shot 2 the farmer drops
#     the sickle and the sheaf falls; from 05 on both are empty-handed.
#   - Crowd: 7-8 villagers + one cart pulled by a brown draft horse (S00006), on the road 02-07;
#     09 the cart stands far right with a few small figures beside it.
#   - Place: 02-03 father and son in the wheat on the near side of the road; 04-07 at the roadside;
#     08 on the dirt road with a fresh track through the wheat; 09 in the crushed field.
#   - Smoke: none before 08; a faint thread on the horizon in 08; two columns in 09 that thicken at 6s.
#   - Sound bed: wind over wheat in every clip; ground rumble / engine drone from 03 to 09 (fading in 09);
#     propeller drone 05-08.
# Clip00003 is now generated here too (it used to be maintained by hand).
import os
D = r'D:\ProgrammingProjects\nex_drama\short-drama-workbench\漫剧\作品\九月的麦浪\单集制作\EP001'
STYLE = ('写实二战历史电影质感，阴天正午的漫射自然光，天空灰白带薄雾，低对比、低饱和，青黄相间、尚未完全成熟的麦田，长焦纪实镜头，轻微胶片颗粒；'
         '画面是干净的原始镜头，不出现任何字幕、标题、文字或水印。')
CLEAN = '所有载具、军机和军服都是素净的纯色，没有任何标志、编号、条纹或文字。'
HILL = '一道平缓光秃的长坡，坡顶线是一条横贯画面的低弧线，坡面长满青黄的麦子'
SUB = {
 'C00001-A': '是[C00001-A]中的虚构波兰农民，约五十岁，黑色呢料贝雷帽、浓密灰褐色八字胡、脸庞方正粗粝，米白色无领粗布衬衫外罩深灰褐色粗呢马甲；只保留身份与服装。',
 'C00001-B': '是[C00001-B]中的同一位农民，没有帽子，灰褐色短发被风吹乱，浓密八字胡，米白色无领粗布衬衫外罩深灰褐色粗呢马甲；只保留身份与服装。',
 'C00002-A': '是[C00002-A]中的虚构男孩，约十岁，浅亚麻色短发、圆脸、脸颊干净肤色均匀，米白色粗布衬衫、深棕色背带短裤；只保留身份与服装。',
 'S00006': '是[S00006]中麦田土路上的七八个逃难村民和一辆装满家当的马车：棕色挽马、抱孩子的妇女、老人、雨伞和包袱，1930年代东欧乡村粗布衣服；只保留人群构成、服装与空间关系，人数保持七八个，群众面部不做特写。',
 'S00001': '是[S00001]中阴天下青黄相间、随缓坡起伏的麦田平原与斜穿麦田的土路；只保留空间与光线锚点。',
 'S00002': '是[S00002]中被履带碾过的麦田：笔直的焦黑车辙、倒伏折断的麦秆、远处地平线两道黑烟；只保留空间与光线锚点。',
 'P00001': '是[P00001]中以宽正面散开队形推进的老式铁灰色铆接轻型履带战车，车身小巧、小型炮塔、宽履带，车顶坐着戴深色头盔、穿灰绿色粗布外套的乘员，素净涂装；只保留载具、乘员外观与散开队形。',
 'P00002': '是[P00002]中零散分布、没有整齐队形的老式单翼螺旋桨飞机，机身素净统一的深铁灰色；只保留机型、涂装与零散分布。',
}


def write(clip, txt):
    open(os.path.join(D, f'视频_{clip}.prompt.txt'), 'w', encoding='utf-8', newline='\n').write(txt)
    print('wrote', clip)


def ref(clip, labels, summary, retention, shots, sound, extra=''):
    lines = ['subject_definitions:']
    for i, lb in enumerate(labels, 1):
        lines.append(f'<Subject {i}> ' + SUB[lb])
    lines += ['', 'summary:', '[reference generation] ' + summary, '', 'retention_analysis:']
    lines += retention
    lines += ['', 'detailed_description:', STYLE + (' ' + extra if extra else '')]
    lines += shots
    lines += ['', 'overall_soundscape: ' + sound, '', 'non_diegetic_music: N/A', '']
    write(clip, '\n'.join(lines))


def i2v(clip, tag, body, sound):
    write(clip, f'For the target video, at 0.00 seconds into the target video, [{tag}] (from [Shot 1]) is fully referenced.\n\n'
                f'integrated_multimodal_description: {body}\n\noverall_soundscape: {sound}\n\nnon_diegetic_music: N/A\n')


# ---- Clip00001: hook (flash-forward of the Clip00004 reveal). Same hill seen from inside the wheat.
i2v('Clip00001', 'S00005',
    '[Shot 1] ' + STYLE + ' ' + CLEAN + '全程常速，不使用慢镜头。开场画面严格对应[S00005]：大远景，镜头低低地藏在麦田里，'
    f'画面中部是{HILL}，坡顶上两三辆老式铁灰色履带战车刚刚翻过坡顶，车顶坐着乘员，沿整条坡顶线还有十几辆战车的炮塔顶正从坡后冒出、左右散开，前景是近处的麦穗；'
    '保留坡顶、战车位置、麦田与天空的构图，16:9横构图。0-1.5秒，坡顶后的战车一辆接一辆翻过坡顶、露出整个车身，散开着顺坡朝镜头方向压下来，坡顶后扬起尘土。\n'
    '[Shot 2] At 00:01.500, the camera cuts to 贴地特写，极低角度，固定机位：一株青黄的麦穗立在黑泥上，1.5-3秒沉重的铁齿履带从画面右上方压下来，把麦穗压进黑泥，麦秆折断，麦粒向四周崩飞，溅进泥浆；'
    '3-4秒履带继续向画面左侧碾过去，泥浆被翻起。',
    '第0秒起履带金属咆哮直接炸响，不做渐入，伴随引擎低频轰鸣；0-1.5秒麦秆成片折断的脆响与泥块崩落声；1.5秒切镜后铁齿碾压的沉闷挤压声，麦粒噼啪溅进泥浆；无任何人声。')

# ---- Clip00002: calm before. Father and son in the wheat on the near side of the road; cart goes right -> left.
ref('Clip00002', ['C00001-A', 'C00002-A', 'S00006', 'S00001'],
    '<Subject 1>和<Subject 2>在<Subject 4>土路近侧的麦田里割麦，中景土路上<Subject 3>的一辆逃难马车从画面右侧向左侧缓缓经过；随后切到<Subject 1>直起身、目送马车向左远去的长焦近景，两个镜头。',
    ['<Subject 1>（[Shot 1]、[Shot 2]）：fully_preserved - 保留面孔、贝雷帽、八字胡与服装，姿态与构图由镜头决定。',
     '<Subject 2>（[Shot 1]）：fully_preserved - 保留面孔、发型与衣着，姿态由镜头决定。',
     '<Subject 3>（[Shot 1]、[Shot 2]）：partially_preserved - 保留马车、棕色挽马、人群服装与构成，人数与站位由镜头决定。',
     '<Subject 4>（[Shot 1]、[Shot 2]）：fully_preserved - 保留麦田、土路与阴天光线。'],
    ['[Shot 1] 0-3秒，中景，长焦，固定机位带轻微手持，16:9横构图，前后纵深。前景麦田里，戴着黑色贝雷帽的<Subject 1>弯腰挥镰割麦，<Subject 2>在他身边抱着一捆麦束；'
     '中景横穿画面的土路上，<Subject 3>中一辆由棕色挽马拉着、载满家当、坐着妇女和孩子的马车从画面右侧向左侧缓缓驶过，几个背着包袱的村民跟在车后。'
     '画面中清楚的人物只有<Subject 1>与<Subject 2>，其余村民在中景。',
     '[Shot 2] At 00:03.000, the camera cuts to 长焦近景，固定机位：<Subject 1>直起身，右手还握着镰刀，黑色贝雷帽下眉头紧锁，目光追着马车望向画面左侧；'
     '背景虚化的马车和村民继续向画面左侧走过（人物在画面右侧，背景人群在左侧）。'],
    '镰刀割麦的嚓嚓声在3秒处停下；马车木轮的吱呀声、马蹄踏土声、远处人群嘈杂的低语混在一起，听不清任何字句；风吹麦浪的沙沙声贯穿全段。')

# ---- Clip00003: omen. Everyone looks back RIGHT at the empty crest; only dust. Birds flee LEFT.
ref('Clip00003', ['C00001-A', 'C00002-A', 'S00006', 'S00001'],
    '中远景：<Subject 3>的马车和村民在<Subject 4>的土路上停下，回望画面右侧远处那道空无一物的长坡坡顶，前景<Subject 1>与<Subject 2>同样转身望去，远处鸟群惊飞向左，单镜头。',
    ['<Subject 1>（[Shot 1]）：fully_preserved - 保留面孔、贝雷帽与服装，右手提着镰刀，姿态由镜头决定。',
     '<Subject 2>（[Shot 1]）：fully_preserved - 保留面孔、发型与衣着，怀里抱着麦束，姿态由镜头决定。',
     '<Subject 3>（[Shot 1]）：partially_preserved - 保留马车、棕色挽马与人群构成，人数站位由镜头决定。',
     '<Subject 4>（[Shot 1]）：fully_preserved - 保留麦田、土路与阴天光线。'],
    [f'[Shot 1] 全段4秒，中远景，长焦，固定机位，16:9横构图，前后纵深。画面右侧远处是{HILL}，坡顶上空无一物，看不到任何车辆，只有坡后隐约升起的尘土。'
     '0-1.5秒，中景横穿画面的土路上，<Subject 3>的马车和七八个村民停下脚步，一齐回头望向画面右侧的坡顶，棕色挽马不安地扬起头。'
     '1.5-4秒，前景麦田里，戴着黑色贝雷帽、右手提着镰刀的<Subject 1>和怀里抱着麦束的<Subject 2>也转身望向画面右侧的坡顶，<Subject 1>用空着的左手按住<Subject 2>的肩；'
     '远处树林上空一大群飞鸟惊起，黑压压向画面左侧逃去。两人始终完整地留在画面中，画面中清楚的人物只有这两位，其余村民在中景。'],
    '0-1秒风声与零星鸟鸣；1秒起鸟鸣骤停，贴着地面滚来的低频地鸣由弱渐强；挽马不安的嘶鸣与踏蹄声，群鸟振翅惊叫；人群里没有清晰话语。')

# ---- Clip00004: the reveal. Crest at upper RIGHT; tanks sweep down to lower LEFT; the farmer drops the sickle.
ref('Clip00004', ['P00001', 'S00001', 'S00006', 'C00001-A', 'C00002-A'],
    '大远景慢慢揭示：画面右上方长坡的坡顶先冒出天线和炮塔，十几辆<Subject 1>接连翻过坡顶，以宽正面散开的队形向画面左下方顺坡压过<Subject 2>起伏的麦田，'
    '<Subject 3>的一辆马车和七八个难民沿土路夹在战车之间；随后切中景，一辆战车从画面右侧向左开过马车旁几米处，<Subject 4>扔下镰刀把<Subject 5>拉到身后，两个镜头。',
    ['<Subject 1>（[Shot 1]、[Shot 2]）：fully_preserved - 保留车型、车顶乘员与素净涂装，数量与队形由镜头决定。',
     '<Subject 2>（[Shot 1]、[Shot 2]）：fully_preserved - 保留起伏麦田与阴天光线。',
     '<Subject 3>（[Shot 1]、[Shot 2]）：partially_preserved - 保留马车、棕色挽马与人群构成。',
     '<Subject 4>（[Shot 2]）：fully_preserved - 保留面孔、贝雷帽与服装；扔下镰刀属于剧情动作。',
     '<Subject 5>（[Shot 2]）：fully_preserved - 保留面孔、发型与衣着；麦束掉落属于剧情动作。'],
    [f'[Shot 1] 0-5秒，大远景，高机位长焦，固定机位，16:9横构图。高机位俯瞰，画面右上方是{HILL}，坡顶起初空无一物；一条土路从画面右侧斜穿坡下的田野，伸向画面左下方。'
     '0-1.5秒，坡顶后先冒出几根天线和炮塔顶，尘土从坡后升起。1.5-3.5秒，十几辆<Subject 1>一辆接一辆翻过坡顶，露出整个车身，每辆车顶坐着两三名乘员。'
     '3.5-5秒，战车以宽正面散开、前后三四排错落、彼此相隔几十米的队形，从画面右上方顺坡向画面左下方压下来，铺满整片坡面麦田；'
     '土路上<Subject 3>的一辆马车和七八个难民被夹在战车之间，同样向画面左侧移动。战车和人在画面中都很小，田野占主导；慢慢揭示，越来越多。',
     '[Shot 2] At 00:05.000, the camera cuts to 中景，平视长焦，轻微手持：5-8秒，一辆车顶坐着乘员的<Subject 1>从画面右侧向左侧开过土路旁的麦田，离马车只有几米，履带碾倒麦子，棕色挽马受惊扬头；'
     '前景路边，戴着黑色贝雷帽的<Subject 4>扔下手里的镰刀，一把将<Subject 5>拉到自己身后，<Subject 5>怀里的麦束散落在地上。画面中清楚的人物只有这两位，乘员在中景。'],
    '0-1.5秒坡后传来越来越近的低频引擎咆哮，先闻其声；1.5-5秒引擎群轰鸣与履带碾过麦秆的金属声随战车翻过坡顶迅速放大；5秒后近处一辆战车的轰鸣最响，挽马惊嘶，镰刀落地一声闷响，尘土翻卷；人群里没有清晰话语。', CLEAN)

# ---- Clip00005: planes come in from upper RIGHT and pass LEFT; everyone empty-handed now.
ref('Clip00005', ['P00002', 'S00006', 'C00001-A', 'C00002-A', 'S00001'],
    '灰白天空下<Subject 1>零散的机群从画面右上方飞来、向左飞去，随后切中景：<Subject 2>的村民与<Subject 3>、<Subject 4>在<Subject 5>的土路边仰头望天，两个镜头。',
    ['<Subject 1>（[Shot 1]）：fully_preserved - 保留机型、素净涂装与高低错落的零散分布。',
     '<Subject 2>（[Shot 2]）：partially_preserved - 保留马车、棕色挽马、人群构成与服装。',
     '<Subject 3>（[Shot 2]）：fully_preserved - 保留面孔、贝雷帽与服装，空手。',
     '<Subject 4>（[Shot 2]）：fully_preserved - 保留面孔、发型与衣着，空手。',
     '<Subject 5>（[Shot 1]、[Shot 2]）：fully_preserved - 保留田野与阴天光线。'],
    ['[Shot 1] 0-3秒，大远景仰角，固定机位，16:9横构图。灰白的云层下，二三十架<Subject 1>零散地从画面右上方飞来、朝画面左侧飞去，没有整齐的队形，高低错落、远近不一、间距杂乱，由小变大，'
     '飞机始终在中远景，下方是远处的田野与地平线。',
     '[Shot 2] At 00:03.000, the camera cuts to 中景，长焦，固定机位：土路上<Subject 2>的七八个村民、马车上的妇女和孩子仰头望天，目光从画面右上方慢慢移向左上方，有人下意识缩起肩膀；'
     '前景路边，戴着黑色贝雷帽的<Subject 3>和<Subject 4>也抬起头，<Subject 4>贴在<Subject 3>身边，两人手里都没有拿东西。两人面部清楚，其余村民在中景。'],
    '0-3秒高空螺旋桨轰鸣由远及近、全向包围，声压持续上升；地面上战车引擎的低频底噪始终不断；3秒后轰鸣压在头顶，马匹不安地踏蹄；人群里没有清晰话语。', CLEAN)

# ---- Clip00006: over-the-shoulder from the roadside; the tank crosses RIGHT -> LEFT; the crewman glances toward camera side.
ref('Clip00006', ['C00001-A', 'C00002-A', 'P00001', 'S00001'],
    '过肩：<Subject 1>的背影看着一辆<Subject 3>从画面右侧驶入、在几米外的麦田里向左开过，<Subject 2>贴在他身边；随后切近景，车顶一名乘员偏头朝路边瞥一眼又转回前方，两个镜头。',
    ['<Subject 1>（[Shot 1]）：fully_preserved - 保留贝雷帽、背影体型与服装，空手。',
     '<Subject 2>（[Shot 1]）：fully_preserved - 保留发型与衣着，空手。',
     '<Subject 3>（[Shot 1]、[Shot 2]）：fully_preserved - 保留车型、乘员外观与素净涂装。',
     '<Subject 4>（[Shot 1]、[Shot 2]）：fully_preserved - 保留麦田与阴天光线。'],
    ['[Shot 1] 0-3秒，过肩中景，长焦，固定机位，16:9横构图。<Subject 1>的背影和黑色贝雷帽占画面左侧前景，<Subject 2>贴在他右侧身边，两人空着手站在路边；'
     '一辆<Subject 3>从画面右侧驶入，在他们面前几米外的麦田里缓缓向画面左侧开过，车顶坐着三名乘员，履带碾倒麦子扬起尘土。两人始终完整地留在画面中。',
     '[Shot 2] At 00:03.000, the camera cuts to 近景，低角度仰拍，固定机位：<Subject 3>车顶的一名乘员戴着防风镜，口鼻被尘巾遮住，穿纯色灰绿色粗布外套，外套的领口、肩部和袖子都是同一种纯色布料；'
     '3-4.5秒他偏头朝镜头这一侧的路边瞥了一眼，镜片反着灰白的天光，看不见眼睛；4.5-6秒他转回前方，战车载着他向画面左侧驶离。乘员面部被遮住，没有可辨认的五官特征。'],
    '0-3秒引擎轰鸣由画面右侧逼近，履带碾地声最响一拍，尘土簌簌；3秒后引擎声随车向左远去渐渐降低，风声持续；无任何人声。', CLEAN)

# ---- Clip00007: low pass RIGHT -> LEFT; the beret flies off to the LEFT; from here on, no beret.
ref('Clip00007', ['C00001-A', 'C00002-A', 'P00002', 'S00006', 'S00001'],
    '一架<Subject 3>从画面右侧贴着麦梢向左低空掠过<Subject 5>的土路上空，<Subject 4>的人群伏低；随后切近景，<Subject 1>的贝雷帽被气流卷向画面左侧，他护住<Subject 2>的头，两个镜头。',
    ['<Subject 1>（[Shot 1]、[Shot 2]）：fully_preserved - 保留面孔与服装；开场戴贝雷帽，贝雷帽在[Shot 2]被气流卷走属于剧情动作，之后不再戴帽。',
     '<Subject 2>（[Shot 1]、[Shot 2]）：fully_preserved - 保留面孔、发型与衣着。',
     '<Subject 3>（[Shot 1]）：fully_preserved - 保留机型与素净涂装，飞行路线由镜头决定。',
     '<Subject 4>（[Shot 1]）：partially_preserved - 保留马车、棕色挽马与人群构成。',
     '<Subject 5>（[Shot 1]、[Shot 2]）：fully_preserved - 保留麦田、土路与阴天光线。'],
    ['[Shot 1] 0-3秒，中远景，固定机位带轻微震动，16:9横构图。一架<Subject 3>从画面右侧贴着麦梢呼啸掠过土路上空、向画面左侧飞去，机身是素净的深铁灰色，气流把一大片麦浪成片压倒；'
     '土路上马车旁的<Subject 4>纷纷伏低，挽马受惊；前景路边，戴着黑色贝雷帽的<Subject 1>和<Subject 2>站在一起，两人空着手。',
     '[Shot 2] At 00:03.000, the camera cuts to 近景，固定机位带轻微震动：3-4.5秒，<Subject 1>头上的黑色贝雷帽被气流卷走，旋转着向画面左侧飞出画面；'
     '4.5-6秒，枯草和麦糠扑面，他抬臂护住<Subject 2>的头，没有帽子的灰褐色短发被吹乱。画面中清楚的人物只有这两位。'],
    '0-1.5秒尖锐的多普勒啸叫由画面右侧远处轰然炸近；1.5-3秒狂风与麦浪大面积倒伏的声浪，马受惊嘶鸣；3秒后狂风持续，衣料猎猎作响，啸叫向左远去；远处战车引擎底噪不断；人群里没有清晰话语。', CLEAN)

# ---- Clip00008: first frame v3 (boy + hatless farmer, fresh track, faint smoke). Plane crosses RIGHT -> LEFT;
#      ends with the farmer's arm around the boy = the opening state of Clip00009.
i2v('Clip00008', 'Clip00008-首帧参考',
    '[Shot 1] ' + STYLE + ' ' + CLEAN + '开场画面严格对应[Clip00008-首帧参考]：横构图的远景，约十岁的男孩小小地站在画面中下部麦田边的土路上，双手捂住耳朵、仰头望向天空；'
    '他身后偏画面右侧两三米处，没有戴帽子、头发凌乱的农民正从路边撑起身来；土路旁的麦田里有一道被履带压倒的车辙，远处地平线隐约一缕细细的黑烟；画面上方三分之二是大片灰白的阴天天空。'
    '保留两人的发型、衣着、位置与构图。全段5秒，固定机位，画面中只有这两位人物，都很小。'
    '0-1.5秒，男孩捂着耳朵仰头望天，风吹动他的头发和衣角；农民站直身子，也仰头望天。'
    '1.5-3.5秒，高空远处一架很小的飞机剪影从画面右上方向左横过天空，飞机始终很小、只是一个深色的剪影；它的影子从田野上快速扫过两人。'
    '3.5-5秒，农民走到男孩身边，用一只手臂搂住他的肩，男孩放下捂耳朵的手，两人一起望向飞机远去的画面左侧。',
    '0-1.5秒头顶螺旋桨轰鸣盘旋，风声，远处战车引擎的低频底噪；1.5-3.5秒轰鸣最响一拍，随即向左移走；3.5-5秒轰鸣转远，只剩风声和极远的引擎底噪；无任何人声。')

# ---- Clip00009: ending. Same hug as the end of 08; the cart is far RIGHT; the tanks drive off toward the smoke.
ref('Clip00009', ['C00001-B', 'C00002-A', 'P00001', 'S00002'],
    '过肩：没有帽子的<Subject 1>搂着<Subject 2>站在<Subject 4>的碾烂麦田里，地平线上两道黑烟；随后切到他的主观视角，<Subject 3>的车队沿焦黑车辙朝黑烟方向驶向地平线，黑烟变浓，两个镜头。',
    ['<Subject 1>（[Shot 1]）：fully_preserved - 保留凌乱短发、八字胡与服装（无帽），背影姿态由镜头决定。',
     '<Subject 2>（[Shot 1]）：fully_preserved - 保留发型与衣着。',
     '<Subject 3>（[Shot 2]）：fully_preserved - 保留车型与素净涂装，远景下车形缩小。',
     '<Subject 4>（[Shot 1]、[Shot 2]）：fully_preserved - 保留被碾麦田、车辙走向、远处两道黑烟与阴天光线。'],
    ['[Shot 1] 0-3秒，过肩中景，固定机位，16:9横构图。<Subject 1>的背影占画面左下前景，没有帽子，灰褐色短发凌乱，一只手臂搂着他右侧身边的<Subject 2>，两人空着手；'
     '他们面前是被碾烂的麦田，大片麦秆倒伏，焦黑笔直的车辙伸向远方，地平线上村庄方向升着两道黑烟；画面右侧远处停着那辆装满家当的马车和棕色挽马，马车旁站着几个小小的村民身影。画面中清楚的人物只有这两位。',
     '[Shot 2] At 00:03.000, the camera cuts to <Subject 1>的主观视角，镜头高度与成年人站立时的视线齐平，极缓慢推近：3-6秒，被压倒的麦秆和焦黑车辙从画面下缘一路延伸到地平线，'
     '<Subject 3>以散开的队形朝地平线上的黑烟方向驶去，越来越小，车尾拖着烟尘；6-8秒，车队快要消失在地平线上，村庄方向的两道黑烟陡然变浓、升得更高。画面中没有人物。'],
    '0-3秒风吹过倒伏麦秆的空旷沙沙声，远去的引擎轰鸣；3-6秒车队轰鸣渐远，变成压抑的底噪；6-8秒远处一声极沉闷的爆炸回响，随后只剩风声；无任何人声。', CLEAN)
