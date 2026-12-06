"""Explainer videos with the plugin's environment: voice, render and assemble, on macOS and Windows.

Run in the video's own folder, which holds script.json and scenes.py:

  video.py voice                 speaks script.json with the voice -> audio/<scene>.wav, timings.json, video.srt
  video.py render [--draft]      renders the scenes of scenes.py with Manim (draft: 480p, 15 fps)
  video.py build <name>.mp4      joins picture and sound per scene, then all scenes, with subtitles
  video.py all <name>.mp4        voice, render and build

script.json: {"S1": ["sentence", ...], "S2": [...]} - scene names in order, one list of sentences each.
Optional "_spoken": {"HTML": "H T M L"} - how a word is said where the voice reads it wrong.
scenes.py: `from explainer import *` and one class per scene, named like the keys of script.json,
derived from Base (see explainer.py). Nothing is sent anywhere: the voice runs on this machine.
"""
import glob
import json
import os
import subprocess
import sys
import wave

HERE = os.path.dirname(os.path.abspath(__file__))
VOICE = os.environ.get("EXPLAINER_VOICE") or os.path.join(os.path.dirname(os.path.dirname(sys.executable)), "..", "voice")
RATE, GAP, LEAD, TAIL = 22050, 0.45, 0.5, 1.0


def voice_model():
    if os.path.isfile(VOICE):
        return VOICE
    found = sorted(glob.glob(os.path.join(VOICE, "*.onnx")))
    if not found:
        sys.exit("Keine Stimme gefunden: " + VOICE)
    return found[0]


def load_script():
    with open("script.json", encoding="utf-8") as f:
        data = json.load(f)
    spoken = data.pop("_spoken", {})
    return data, spoken


def stamp(t):
    ms = int(round(t * 1000))
    h, ms = divmod(ms, 3600000)
    m, ms = divmod(ms, 60000)
    s, ms = divmod(ms, 1000)
    return f"{h:02}:{m:02}:{s:02},{ms:03}"


def voice():
    from piper_tts import PiperVoice
    import io

    script, spoken_as = load_script()
    model = PiperVoice.load(voice_model())
    os.makedirs("audio", exist_ok=True)
    silence = lambda seconds: b"\0\0" * int(seconds * RATE)
    timings, subtitles, offset = {}, [], 0.0
    for key, sentences in script.items():
        frames, beats, t = silence(LEAD), [], LEAD
        for i, sentence in enumerate(sentences):
            said = sentence
            for word, sound in spoken_as.items():
                said = said.replace(word, sound)
            buffer = io.BytesIO()
            with wave.open(buffer, "wb") as w:
                model.synthesize_wav(said, w)
            buffer.seek(0)
            with wave.open(buffer) as w:
                if w.getframerate() != RATE or w.getnchannels() != 1 or w.getsampwidth() != 2:
                    sys.exit("Die Stimme liefert nicht 22050 Hz mono 16 bit")
                data = w.readframes(w.getnframes())
            seconds = len(data) / 2 / RATE
            beats.append({"text": sentence, "start": round(t, 3), "dur": round(seconds, 3)})
            subtitles.append(f"{len(subtitles) + 1}\n{stamp(offset + t)} --> {stamp(offset + t + seconds)}\n{sentence}\n")
            frames += data
            t += seconds
            if i < len(sentences) - 1:
                frames += silence(GAP)
                t += GAP
        frames += silence(TAIL)
        with wave.open(os.path.join("audio", key + ".wav"), "wb") as w:
            w.setnchannels(1)
            w.setsampwidth(2)
            w.setframerate(RATE)
            w.writeframes(frames)
        total = len(frames) / 2 / RATE
        timings[key] = {"beats": beats, "total": round(total, 3)}
        offset += total
    with open("timings.json", "w", encoding="utf-8") as f:
        json.dump(timings, f, ensure_ascii=False, indent=1)
    with open("video.srt", "w", encoding="utf-8") as f:
        f.write("\n".join(subtitles))
    print("Ton:", ", ".join(f"{k} {v['total']:.1f} s" for k, v in timings.items()), f"– zusammen {offset:.0f} s")


def render(draft=False):
    script, _ = load_script()
    env = dict(os.environ, PYTHONPATH=HERE + os.pathsep + os.environ.get("PYTHONPATH", ""), PYTHONIOENCODING="utf-8")
    size = ["-r", "854,480", "--frame_rate", "15"] if draft else ["-r", "1920,1080", "--frame_rate", "30"]
    command = [sys.executable, "-m", "manim", "--disable_caching", "--progress_bar", "none", "--media_dir", "media", *size, "scenes.py", *script]
    result = subprocess.run(command, env=env)
    if result.returncode:
        sys.exit("Manim endete mit Fehler " + str(result.returncode))
    print("Szenen fertig:", ", ".join(scene_file(k) for k in script))


def scene_file(key):
    found = sorted(glob.glob(os.path.join("media", "videos", "scenes", "*", key + ".mp4")), key=os.path.getmtime)
    if not found:
        sys.exit(f"Szene {key} ist nicht gerendert")
    return found[-1]


def ffmpeg(*args):
    import imageio_ffmpeg

    result = subprocess.run([imageio_ffmpeg.get_ffmpeg_exe(), "-loglevel", "error", "-y", *args])
    if result.returncode:
        sys.exit("ffmpeg endete mit Fehler " + str(result.returncode))


def build(target):
    script, _ = load_script()
    os.makedirs("parts", exist_ok=True)
    parts = []
    for key in script:
        sound = os.path.join("audio", key + ".wav")
        with wave.open(sound) as w:
            seconds = w.getnframes() / w.getframerate()
        part = os.path.join("parts", key + ".mp4")
        # The picture is held on its last frame for as long as the sound runs.
        ffmpeg("-i", scene_file(key), "-i", sound, "-map", "0:v", "-map", "1:a", "-vf", "tpad=stop_mode=clone:stop_duration=2",
               "-c:v", "libx264", "-crf", "20", "-preset", "medium", "-pix_fmt", "yuv420p", "-r", "30",
               "-c:a", "aac", "-b:a", "160k", "-ar", "44100", "-t", f"{seconds:.3f}", part)
        parts.append(part)
    with open(os.path.join("parts", "list.txt"), "w", encoding="utf-8") as f:
        f.writelines(f"file '{os.path.abspath(p).replace(os.sep, '/')}'\n" for p in parts)
    joined = os.path.join("parts", "joined.mp4")
    ffmpeg("-f", "concat", "-safe", "0", "-i", os.path.join("parts", "list.txt"), "-c", "copy", joined)
    ffmpeg("-i", joined, "-i", "video.srt", "-map", "0", "-map", "1", "-c", "copy", "-c:s", "mov_text", "-metadata:s:s:0", "language=ger", target)
    subtitles = os.path.splitext(target)[0] + ".srt"
    with open("video.srt", encoding="utf-8") as f, open(subtitles, "w", encoding="utf-8") as g:
        g.write(f.read())
    total = sum(v["total"] for v in json.load(open("timings.json", encoding="utf-8")).values())
    print(f"Fertig ({total:.0f} s):", os.path.abspath(target), "und", os.path.abspath(subtitles))


def main(argv):
    if not argv or argv[0] not in ("voice", "render", "build", "all"):
        sys.exit(__doc__)
    step = argv[0]
    target = next((a for a in argv[1:] if a.endswith(".mp4")), "video.mp4")
    if step in ("voice", "all"):
        voice()
    if step in ("render", "all"):
        render(draft="--draft" in argv)
    if step in ("build", "all"):
        build(target)


if __name__ == "__main__":
    main(sys.argv[1:])
