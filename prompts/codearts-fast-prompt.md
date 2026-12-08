# CodeArts Agent Fast-Build Prompt (AI Passport CodeLabs)

Pair the **Common Fast Prompt** below with any one of the three case prompts (Name Badge / Pixel Pet / Offline Pomodoro) inside a pre-warmed CodeLabs starter workspace.

## Common Fast Prompt (English)

```text
Use the complete AI Passport project open in this workspace.
Read AGENTS.md first, then inspect main/app_case.h and main/app_case.c.
Only edit main/app_case.c (and main/app_case.h if needed). Do NOT modify sdkconfig, sdkconfig.defaults, partitions.csv, CMakeLists.txt, or components/bsp, and do NOT run fullclean.
Pre-enabled LVGL fonts: lv_font_montserrat_{14,16,20,28,36,48}. Both app_case_start() and app_case_on_key() are called while bsp_lvgl_lock() is already held.
Implement the case below, then run ./tools/fast-build.sh (on macOS/Linux) or .\tools\fast-build.ps1 (on Windows) to build, merge, and verify the 0x0 image.
Report the absolute file path of build/merged.bin, target, byte size, SHA-256, build time, and verification status.
List device checks as NOT RUN until someone tests on the physical card.
Do not flash automatically or perform a full-chip erase.
```

## Case 01 — Name Badge

```text
Create an offline portrait name badge.
Use one brand area at the top: an authorized logo, keeping its aspect ratio and colors, or FOLO LAB text if no logo is provided.
Below the brand area, show ALEX LEE as the largest text. Do not add a second FOLO LAB label.
After a brief welcome, go straight to this name page.
A short press of the physical OK button opens a details page showing Developer.
Another short press of OK returns to the name page.
Keep all text fully visible and easy to read. Use the project's actual button mapping.
```

Round-2 edit:
```text
Change ALEX LEE to MIA CHEN. Keep the single top brand area and the OK page switch unchanged. Rebuild with fast-build and deliver the verified build/merged.bin path and SHA-256.
```

## Case 02 — Pixel Pet

```text
Create an offline pixel pet named Momo.
On startup, show Momo, a small animal, Happy 0 and the hint OK: Feed.
Each short press and release of the physical OK button feeds the pet exactly once: make it jump once and increase Happy by 1.
Ignore long presses. Holding OK must never repeat feeds.
Two separate short presses must produce Happy 2.
Use the project's button events and keep input and animation responsive.
```

Round-2 edit:
```text
Rename Momo to Pip and replace the jump with one blink per feed. Keep exactly +1 per short press and release, with no repeated feeds while held. Rebuild with fast-build and deliver the verified build/merged.bin path and SHA-256.
```

## Case 03 — Offline Pomodoro Timer

```text
Create an offline Pomodoro timer with no cloud API calls.
On startup, show Focus and 01:00 in the idle state. Do not start automatically.
A short press of the physical OK button starts the countdown.
The next short press pauses it, shows Paused and freezes the remaining time.
The next short press resumes from that remaining time.
At 00:00, stop the countdown and show Break.
On the Break screen, a short press of OK resets to Focus and 01:00, idle.
Use monotonic elapsed time so pauses do not consume focus time.
```

Round-2 edit:
```text
Change the focus duration to 25 minutes. Keep start, pause, resume, Break and reset behavior; reset must now return to 25:00, idle. Rebuild with fast-build and deliver the verified build/merged.bin path and SHA-256.
```
