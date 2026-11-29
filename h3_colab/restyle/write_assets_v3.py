# Round-3 (2026-11-28): user showed the film frame (reference shot #8, 15.9s) - tanks are spread across the whole field
# in a wide, staggered formation (3-4 ranks, tens of metres apart), shot from a high aerial angle, tanks small,
# refugee column passing between them. "4列" meant ~4 staggered ranks across the field, not 4 tight columns.
import os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from write_assets import LOOK, RED, write

NOTE = '第三轮（2026-11-28 用户对照电影画面）：'
FORM = ('十几辆老式铆接轻型履带战车以宽正面散开的队形推进，前后分成三四排、左右错开，车与车之间相隔几十米，几乎铺满整片田野；'
        '每辆车顶坐着两三名乘员，车后拖出淡淡的尘土；车身是素净的浅铁灰色，在薄雾里显得发灰发白')
V3 = [
 dict(id='P00001', dir='道具', base='P00001-履带战车队-散开队形-v4', name='老式履带战车队（宽正面散开）', size='1536x1024', kind='载具参考图（横）',
  detail=[NOTE + '电影里坦克不是几列紧挨着的纵队，而是在整片田野上以宽正面散开推进：前后三四排错落、间隔几十米，高机位航拍，坦克在画面里很小。',
          '1939年时期构型的老式铆接轻型履带战车，小型炮塔，车顶坐乘员；素净浅铁灰涂装，无任何标志编号。'],
  prompt=('写实真人电影剧照风格的横构图航拍大远景，高机位俯瞰一片平缓起伏、绵延到远方的青黄相间麦田：' + FORM + '；'
          '战车在画面中都很小，田野、远处的缓坡和灰白的天空占画面主体，规模感很强。' + LOOK + '。车身没有任何标志、编号或文字；画面中没有水印。'),
  hard=[RED, '宽正面散开、三四排错落，不是紧挨着的纵队', '高机位航拍，坦克在画面中很小']),
 dict(id='S00005', dir='场景', base='S00005-麦田战车远景-首帧-v2', name='麦田战车远景·首帧', size='1536x1024', kind='Clip00001 严格首帧（I2VA，横，远景）',
  detail=[NOTE + '首帧同样改为电影里那种宽正面散开的推进：战车分三四排错开、间隔几十米、铺满田野，朝镜头方向推进。', 'Clip00001 第 0 帧必须一眼认出是坦克。'],
  prompt=('写实真人电影剧照风格的横构图大远景，平视略高的机位：一片平缓起伏的青黄相间麦田从近处一直铺到地平线，' + FORM + '，正朝镜头方向推进；'
          '最近的两三辆已经能看清炮塔和车顶的乘员，远处的只是地平线上的小灰点；前景是近处的麦穗，天空灰白带薄雾。' + LOOK + '。车身没有任何标志、编号或文字；画面中没有人物特写、没有水印。'),
  hard=[RED, '远景；第 0 帧一眼认出是坦克', '宽正面散开、三四排错落']),
]

if __name__ == '__main__':
    for s in V3:
        write(s)
