#!/usr/bin/env bash
# Larger review sheet than selfcheck's 200px tiles: 8 frames at 480x274 in a 4x2 grid, for checking
# direction / beret / props / markings by eye. Usage: review_sheet.sh <run> <job_id>
set -e
cd "$(dirname "$0")"
RUN=$1; JOB=$2
V=$(ls runs/$RUN/videos/$JOB*.mp4 | head -1)
D=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$V")
OUT=runs/$RUN/checks/${JOB}_review.jpg
ARGS=(); F=""
for i in 0 1 2 3 4 5 6 7; do
  T=$(python -c "print(round(min($D-0.05, 0.05 + $i*($D-0.1)/7), 2))")
  ARGS+=(-ss "$T" -i "$V"); TS+="$T "
  F+="[$i:v]trim=end_frame=1,scale=480:274[f$i];"
done
ffmpeg -hide_banner -loglevel error -y "${ARGS[@]}" -filter_complex "${F}[f0][f1][f2][f3][f4][f5][f6][f7]xstack=inputs=8:layout=0_0|480_0|960_0|1440_0|0_274|480_274|960_274|1440_274" -frames:v 1 -q:v 3 "$OUT"
echo "$OUT times: $TS"
