#!/bin/sh
set -eu
cd "$(dirname "$0")"
ffmpeg -nostdin -y -v error -f lavfi -i 'testsrc2=size=960x540:rate=25' -f lavfi -i 'sine=frequency=385:sample_rate=48000' -f lavfi -i 'sine=frequency=680:sample_rate=48000' -t 15 -map 0 -map 1 -map 2 -metadata:s:a:0 language=ara -metadata:s:a:1 language=eng -c:v mpeg2video -b:v 1300k -g 12 -c:a mp2 -b:a 160k -f mpegts sample.ts
