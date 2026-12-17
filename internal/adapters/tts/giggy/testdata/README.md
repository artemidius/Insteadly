# Giggy TTS fast-mode fixture

`fast_mono_24k.mp3` is a 0.504 s, 440 Hz sine, mono 24 kHz, 160 kbps MP3 used by the
fast-mode tests. It is generated once, at development time, and committed. Tests never
shell out to ffmpeg/lame.

Generator command (libmp3lame via ffmpeg):

    ffmpeg -hide_banner -loglevel error -y \
      -f lavfi -i "sine=frequency=440:duration=0.504:sample_rate=24000" \
      -ac 1 -ar 24000 -c:a libmp3lame -b:a 160k -write_xing 0 \
      internal/adapters/tts/giggy/testdata/fast_mono_24k.mp3

`-write_xing 0` omits the Xing/Info header frame, which go-mp3 would otherwise decode as
an extra audio frame and skew the duration assertion. go-mp3 emits stereo 16-bit LE
(4 bytes per sample, L==R for this mono source); the adapter takes the left channel.
