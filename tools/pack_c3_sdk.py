#!/usr/bin/env python3
"""Build a self-contained ESP32-C3 trimmed ESP-IDF v5.5.3 + toolchain SDK.

Reads from an existing official ESP-IDF v5.5.3 checkout and/or riscv32-esp-elf
toolchain directory (read-only) and produces a C3-only trimmed package without
modifying source files. Works on macOS, Linux, and Windows.
"""

from __future__ import annotations

import argparse
import os
import shutil
import subprocess
import time
import zipfile
from pathlib import Path

OTHER_CHIPS = {
    "esp32",
    "esp32s2",
    "esp32s3",
    "esp32c2",
    "esp32c5",
    "esp32c6",
    "esp32c61",
    "esp32h2",
    "esp32h21",
    "esp32h4",
    "esp32p4",
    "linux",
}

REMOVE_IDF_COMPONENTS = {
    "xtensa",
    "openthread",
    "ieee802154",
    "esp_hal_ieee802154",
    "ulp",
    "usb",
    "esp_eth",
    "cmock",
    "unity",
    "idf_test",
    "esp_tee",
    "esp_driver_cam",
    "esp_driver_isp",
    "esp_driver_jpeg",
    "esp_driver_ppa",
    "esp_driver_touch_sens",
}

OTHER_MULTILIBS = {
    "rv32i_zicsr_zifencei",
    "rv32imac_zicsr_zifencei",
    "rv32imafc_zicsr_zifencei",
    "rv32imafc_zicsr_zifencei_zba_zbb_zbc_zbs",
}

UNUSED_TOOLCHAIN_BINS = {
    "riscv32-esp-elf-lto-dump",
    "riscv32-esp-elf-lto-dump.exe",
    "riscv32-esp-elf-gprof",
    "riscv32-esp-elf-gprof.exe",
    "riscv32-esp-elf-gcov",
    "riscv32-esp-elf-gcov.exe",
    "riscv32-esp-elf-gcov-dump",
    "riscv32-esp-elf-gcov-dump.exe",
    "riscv32-esp-elf-gcov-tool",
    "riscv32-esp-elf-gcov-tool.exe",
    "riscv32-esp-elf-elfedit",
    "riscv32-esp-elf-elfedit.exe",
}

UNUSED_LIBEXEC_FILES = {
    "lto1",
    "lto1.exe",
    "lto-wrapper",
    "lto-wrapper.exe",
}


def is_other_chip_dir(name: str, rel_parts: list[str]) -> bool:
    low = name.lower()
    # Keep family-wide port/esp32 directories (ESP32 family vs linux host)
    if low == "esp32" and rel_parts and rel_parts[-1] == "port":
        return False
    if low in OTHER_CHIPS:
        return True
    if low.startswith("lib_esp32") and "c3" not in low:
        return True
    if low == "esp32_host":
        return True
    return False


def dir_size_mb(path: Path) -> float:
    total = 0
    for root, _, files in os.walk(path):
        for f in files:
            fp = Path(root) / f
            if not fp.is_symlink():
                try:
                    total += fp.stat().st_size
                except OSError:
                    pass
    return total / (1024 * 1024)


def copy_trimmed_idf(src_idf: Path, dst_idf: Path, idf_version: str) -> None:
    if dst_idf.exists():
        shutil.rmtree(dst_idf)
    dst_idf.mkdir(parents=True, exist_ok=True)

    for root, dirs, files in os.walk(src_idf):
        rel = os.path.relpath(root, src_idf)
        parts = [] if rel == "." else rel.split(os.sep)

        kept_dirs: list[str] = []
        for d in dirs:
            if d == ".git":
                continue
            if not parts and d in ("docs", "examples", ".gitlab", ".github"):
                continue
            if d in ("test_apps", "test", "tests", "host_test", "test_host"):
                continue
            if len(parts) == 1 and parts[0] == "components" and d in REMOVE_IDF_COMPONENTS:
                continue
            if len(parts) >= 2 and parts[0] == "components":
                comp = parts[1]
                if is_other_chip_dir(d, parts):
                    continue
                if comp == "bt" and len(parts) == 2 and d == "esp_ble_mesh":
                    continue
                if comp == "bt" and len(parts) == 3 and parts[2] == "host" and d == "bluedroid":
                    continue
                if (
                    comp == "mbedtls"
                    and len(parts) == 3
                    and parts[2] == "mbedtls"
                    and d in ("docs", "programs", "visualc")
                ):
                    continue
            if len(parts) == 1 and parts[0] == "tools" and d in ("test_apps", "unit-test-app", "ci", "mocks"):
                continue
            kept_dirs.append(d)
        dirs[:] = kept_dirs

        out_dir = dst_idf if rel == "." else dst_idf / rel
        out_dir.mkdir(parents=True, exist_ok=True)
        for f in files:
            s = Path(root) / f
            d = out_dir / f
            if s.is_symlink():
                os.symlink(os.readlink(s), d)
            else:
                shutil.copy2(s, d)

    # Restore Kconfig files from removed bt subtrees so kconfgen works with zero patches
    bt_src = src_idf / "components" / "bt"
    bt_dst = dst_idf / "components" / "bt"
    for sub in ("host/bluedroid", "esp_ble_mesh"):
        sub_src = bt_src / sub
        if not sub_src.exists():
            continue
        for root, _, files in os.walk(sub_src):
            for f in files:
                if "Kconfig" in f:
                    s = Path(root) / f
                    rel_bt = s.relative_to(bt_src)
                    d = bt_dst / rel_bt
                    d.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copy2(s, d)

    # ESP-IDF reads version.txt when .git is absent
    (dst_idf / "version.txt").write_text(f"{idf_version}\n", encoding="utf-8")


def copy_trimmed_toolchain(src_tc: Path, dst_tc: Path, strip_debug: bool) -> None:
    if dst_tc.exists():
        shutil.rmtree(dst_tc)
    dst_tc.mkdir(parents=True, exist_ok=True)

    for root, dirs, files in os.walk(src_tc):
        rel = os.path.relpath(root, src_tc)
        parts = [] if rel == "." else rel.split(os.sep)

        kept_dirs: list[str] = []
        for d in dirs:
            if not parts and d in ("picolibc", "share"):
                continue
            if d in OTHER_MULTILIBS:
                continue
            if len(parts) == 2 and parts == ["riscv32-esp-elf", "lib"] and d == "no-rtti":
                continue
            if len(parts) == 4 and parts[:2] == ["lib", "gcc"] and d in ("no-rtti", "plugin"):
                continue
            kept_dirs.append(d)
        dirs[:] = kept_dirs

        out_dir = dst_tc if rel == "." else dst_tc / rel
        out_dir.mkdir(parents=True, exist_ok=True)
        for f in files:
            if parts == ["bin"] and f in UNUSED_TOOLCHAIN_BINS:
                continue
            if parts == ["riscv32-esp-elf", "lib"] and f.endswith(".a"):
                continue
            # Keep liblto_plugin.{so,dll} (required by -fuse-linker-plugin); drop lto1 (~46 MB)
            if f in UNUSED_LIBEXEC_FILES:
                continue
            s = Path(root) / f
            d = out_dir / f
            if s.is_symlink():
                os.symlink(os.readlink(s), d)
            else:
                shutil.copy2(s, d)

    if strip_debug:
        strip_bin = dst_tc / "bin" / ("riscv32-esp-elf-strip.exe" if os.name == "nt" else "riscv32-esp-elf-strip")
        if strip_bin.exists():
            stripped = 0
            for root, _, files in os.walk(dst_tc):
                for f in files:
                    if f.endswith(".a"):
                        subprocess.run([str(strip_bin), "--strip-debug", str(Path(root) / f)], check=True)
                        stripped += 1
            print(f"Stripped debug info from {stripped} target .a libraries")


def make_zip(src_dir: Path, zip_path: Path) -> None:
    base = src_dir.parent
    with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as zf:
        for root, _, files in os.walk(src_dir):
            for f in files:
                fp = Path(root) / f
                zf.write(fp, fp.relative_to(base))


def main() -> int:
    parser = argparse.ArgumentParser(description="Build ESP32-C3 trimmed ESP-IDF v5.5.3 + toolchain SDK")
    parser.add_argument("--src-idf", default="", help="Path to full ESP-IDF v5.5.3 checkout")
    parser.add_argument("--src-tc", default="", help="Path to full riscv32-esp-elf toolchain directory")
    parser.add_argument("--out", required=True, help="Output directory")
    parser.add_argument("--idf-version", default="v5.5.3")
    parser.add_argument("--tc-platform", default="", help="Platform tag for toolchain archive, e.g. macos-arm64")
    parser.add_argument("--no-strip", action="store_true", help="Skip stripping debug info from target .a libs")
    parser.add_argument("--archive", choices=["none", "tar.xz", "zip"], default="none")
    args = parser.parse_args()

    out_root = Path(args.out).expanduser().resolve()
    out_root.mkdir(parents=True, exist_ok=True)
    t0 = time.time()

    if args.src_idf:
        dst_idf = out_root / "esp-idf-c3"
        print(f"Trimming ESP-IDF {args.idf_version} -> {dst_idf}")
        copy_trimmed_idf(Path(args.src_idf).expanduser(), dst_idf, args.idf_version)
        print(f"  esp-idf-c3 unpacked: {dir_size_mb(dst_idf):.1f} MB")
        if args.archive == "tar.xz":
            arc = out_root / f"esp-idf-{args.idf_version}-c3-lite.tar.xz"
            subprocess.run(
                f'COPYFILE_DISABLE=1 tar --no-xattrs -C "{out_root}" -cf - esp-idf-c3 | xz -T0 -6 > "{arc}"',
                shell=True,
                check=True,
            )
            print(f"  archive: {arc.name} ({arc.stat().st_size / (1024 * 1024):.1f} MB)")
        elif args.archive == "zip":
            arc = out_root / f"esp-idf-{args.idf_version}-c3-lite.zip"
            make_zip(dst_idf, arc)
            print(f"  archive: {arc.name} ({arc.stat().st_size / (1024 * 1024):.1f} MB)")

    if args.src_tc:
        dst_tc = out_root / "riscv32-esp-elf-c3"
        print(f"Trimming riscv32-esp-elf -> {dst_tc}")
        copy_trimmed_toolchain(Path(args.src_tc).expanduser(), dst_tc, strip_debug=not args.no_strip)
        print(f"  riscv32-esp-elf-c3 unpacked: {dir_size_mb(dst_tc):.1f} MB")
        suffix = f"-{args.tc_platform}" if args.tc_platform else ""
        if args.archive == "tar.xz":
            arc = out_root / f"riscv32-esp-elf-14.2.0-c3{suffix}.tar.xz"
            subprocess.run(
                f'COPYFILE_DISABLE=1 tar --no-xattrs -C "{out_root}" -cf - riscv32-esp-elf-c3 | xz -T0 -6 > "{arc}"',
                shell=True,
                check=True,
            )
            print(f"  archive: {arc.name} ({arc.stat().st_size / (1024 * 1024):.1f} MB)")
        elif args.archive == "zip":
            arc = out_root / f"riscv32-esp-elf-14.2.0-c3{suffix}.zip"
            make_zip(dst_tc, arc)
            print(f"  archive: {arc.name} ({arc.stat().st_size / (1024 * 1024):.1f} MB)")

    print(f"Completed in {time.time() - t0:.1f}s")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
