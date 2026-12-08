# CodeLabs Reference Cases (`main/app_case.c`)

All three offline AI Passport CodeLabs exercises drop directly into `main/app_case.c` (invoked by `main/main.c` with `bsp_lvgl_lock()` already held) and build incrementally in **~3–5 seconds** on macOS/Linux (**~5–15 seconds** on Windows with Defender exclusions).

| File | Case | Round-1 Behavior | Round-2 Quick Edit |
| :--- | :--- | :--- | :--- |
| `starter_app_case.c` | Starter | Clean ready screen (`AI Passport` / `Ready for CodeLabs`) | — |
| `case01_badge.c` | Case 01: Name Badge | Brief welcome → single top `FOLO LAB` + largest `ALEX LEE` → short press OK toggles `Developer` details | Change `ALEX LEE` to `MIA CHEN` |
| `case02_pet.c` | Case 02: Pixel Pet | `Momo` + pixel sprite + `Happy 0` + `OK: Feed`; short press+release jumps & `+1`; long press ignored | Rename `Momo` → `Pip` & set `PET_USE_BLINK 1` |
| `case03_pomodoro.c` | Case 03: Pomodoro | `Focus 01:00` idle → OK starts / pauses (`Paused`, monotonic time) / resumes → `00:00` shows `Break` → OK resets | Change `POMODORO_MINUTES 1` to `25` |

> **Hardware verification note**: Verified firmware builds pass `idf.py merge-bin` and `tools/verify_firmware.py` (enforcing `cardid@0x356000` and `recovery@0x700000`). Always validate visual layout and physical button response on an actual AI Passport card or the firmware simulator before shipping.
