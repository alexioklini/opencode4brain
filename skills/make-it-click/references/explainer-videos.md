# Step 4: Narrated explainer videos

Everything for a video is installed on this machine: Manim (animation), a German voice (Piper, "Thorsten") and ffmpeg. Use only these. Nothing goes to the internet, never use an online voice service, never install anything.

- **PY:** `__PYTHON__`
- **Tool:** `__PYTHON__ __SCRIPTS__/video.py` (steps `voice`, `render`, `build`, `all`)
- **Scene helpers:** `__SCRIPTS__/explainer.py` (read it once: colors, `txt`, `box`, `arrow`, `bullets`, `Base`)

If PY does not exist or does not start, the setup is still running or failed: read `__STATUS__`, tell the user what it says and stop.

__SHELL__

A video takes some minutes. Before you start, tell the user the plan in two lines (scenes, length) unless they already asked for exactly this.

## Pipeline

Work in a new folder for the video, e.g. `erklärvideos/<topic>/` in the current project, and run every command there.

1. **Script** – `script.json`: `{"S1": ["Satz.", "Satz."], "S2": [...]}`. Write the narration first, in STE style; short sentences are easier to hear. One idea per scene, 4–8 scenes, 1–3 minutes. Numbers and abbreviations as they are spoken ("dreiundzwanzig"); for words the voice reads wrong add `"_spoken": {"HTML": "H T M L"}`.
2. **Voice** – `PY video.py voice` → `audio/`, `timings.json` (start of every sentence), `video.srt`.
3. **Scenes** – `scenes.py`: `from explainer import *`, one class per key of script.json, derived from `Base`. Show a thing with its sentence: `self.at(i, FadeIn(x))` starts at sentence i; `self.later(...)` follows; end with `self.finish()`. No LaTeX: formulas as `txt("a² + b² = c²")`. Keep the screen simple: few elements, large labels, everything within x ±6.5 and y ±3.6.
   Manim mistakes seen before: `FadeIn(x, shift=UP)` (not `direction=`), `Dot(point=[x, y, 0])` (not `pos=`), `VGroup` holds only objects, never a position; place with `.move_to([x, y, 0])`, `.next_to(other, DOWN)`, `.to_edge(UP)`.
4. **Check** – `PY video.py render --draft` (fast, 480p). On an error fix only that scene. Look at a frame if you can.
5. **Final** – `PY video.py render` then `PY video.py build <name>.mp4` → `<name>.mp4` with subtitles and `<name>.srt`; it prints the length. Use no `ffprobe` or other programs.

`PY video.py all <name>.mp4` does steps 2 and 5 in one go after a change of the text.

## Rules

- The main point in the first 15 seconds, then build it up; end with a short recap scene (2–4 points).
- Show it before or while you say it, not after.
- Colors with one meaning each (`OK` good, `WN` warning, `BAD` problem, `HI` highlight, else grey).
- Deliver the `.mp4`, the `.srt` and the folder with `script.json`, so the user can change the text and build again.
