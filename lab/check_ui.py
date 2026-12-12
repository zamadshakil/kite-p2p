"""Optional end-to-end check. Pass an executable and a NEW output directory."""

import subprocess as sp
import sys
import re
import json
import os
import tempfile
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

if len(sys.argv) != 3:
    raise SystemExit("Usage: python lab/check_ui.py PATH_TO_KITE NEW_DIRECTORY")
exe = str(Path(sys.argv[1]).resolve(strict=True))
work = Path(sys.argv[2])
work.mkdir()


def browser(p):
    options = {}
    if "KITE_CHROME" in os.environ:
        options["executable_path"] = os.environ["KITE_CHROME"]
    return p.chromium.launch(
        headless=True,
        args=["--disable-background-networking", "--disable-sync", "--no-first-run"],
        **options,
    )


opts = dict(text=True, creationflags=getattr(sp, "CREATE_NO_WINDOW", 0))
with tempfile.TemporaryDirectory(dir=work) as folder:

    def create(n):
        t = sp.check_output([exe, "identity", n], cwd=folder, **opts)
        return re.search(r"[0-9a-f]{64}", t)[0]

    a, b = create("alice"), create("bob")
    for tcp in ([], ["-tcp"]):
        addr = "127.0.0.1:19443"
        c = sp.Popen(
            [
                exe,
                "listen",
                "-id",
                "alice",
                "-peer",
                "bob.crt",
                "-pin",
                b,
                "-addr",
                addr,
            ]
            + tcp,
            stdout=sp.PIPE,
            stderr=sp.STDOUT,
            cwd=folder,
            **opts,
        )
        try:
            line = c.stdout.readline()
            assert "Listening" in line, line
            r = sp.run(
                [
                    exe,
                    "send",
                    "-id",
                    "bob",
                    "-peer",
                    "alice.crt",
                    "-pin",
                    a,
                    "-addr",
                    addr,
                ]
                + tcp,
                input="~moving\nplaced\n/quit\n",
                capture_output=True,
                timeout=10,
                cwd=folder,
                **opts,
            )
            rr = c.communicate(timeout=7)[0]
            assert (
                r.returncode == 0
                and c.returncode == 0
                and 'committed=2 "placed"' in rr
                and "Receipt 2 kind 0x" in r.stdout
            ), (r, rr)
            print("TWO PROCESSES", "TLS/TCP" if tcp else "QUIC", rr.strip())
        finally:
            if c.poll() is None:
                c.terminate()
s = sp.Popen([exe, "demo"], stdout=sp.PIPE, stderr=sp.STDOUT, **opts)
try:
    s.stdout.readline()
    url = s.stdout.readline().strip()
    assert url.startswith("http://127.0.0.1:")
    with sync_playwright() as p:
        br = browser(p)
        pg = br.new_page(
            viewport={"width": 1360, "height": 920}, device_scale_factor=1.25
        )
        pg.set_default_timeout(5000)
        errors = []
        pg.on("pageerror", lambda x: errors.append(str(x)))
        pg.goto(url)

        def view(name, w, h, full=False):
            pg.set_viewport_size({"width": w, "height": h})
            pg.wait_for_timeout(125)
            assert pg.locator("body").evaluate("el=>el.scrollWidth") <= w
            pg.screenshot(path=str(work / name), full_page=full)

        def finished(label):
            expect(pg.locator("#progress")).to_have_text(
                "3 rounds complete", timeout=10000
            )
            with pg.expect_download() as dlr:
                pg.click("#export")
            obj = json.loads(dlr.value.path().read_text())
            assert len(obj) == 3 and all(len(item["Rows"]) == 9 for item in obj)
            (work / ("live-" + label + ".json")).write_text(
                json.dumps(obj, indent=2) + "\n", encoding="utf8"
            )
            print(
                label,
                pg.locator("#lead").inner_text()
                + " "
                + pg.locator("#why").inner_text().replace("\n", " "),
            )

        finished("24ms")
        view("dashboard.png", 1440, 944, True)
        view("projector.png", 1280, 720)
        view("desktop.png", 1440, 960)
        pg.click("#finalTab")
        pg.click("#play")
        pg.wait_for_timeout(370)
        pg.click("#play")
        pg.select_option("#opp", "7")
        view("final.png", 1260, 820)
        pg.click("#moveTab")
        pg.select_option("#opp", "1")
        view("small.png", 390, 844, True)
        pg.select_option("#off", "75")
        pg.click("#racebtn")
        finished("75ms")
        with pg.expect_download() as dl:
            pg.click("#export")
        j = json.loads(dl.value.path().read_text())
        assert len(j) == 3 and len(j[0]["Rows"]) == 9 and j[0]["GapMS"] == 75
        pg.select_option("#off", "43")
        pg.click("#racebtn")
        finished("43ms")
        pg.select_option("#off", "110")
        pg.click("#finalTab")
        pg.click("#racebtn")
        finished("110ms")
        pg.select_option("#opp", "8")
        view("missing.png", 1350, 820)
        pg.select_option("#off", "0")
        pg.select_option("#lag", "0")
        pg.locator("#racebtn").focus()
        pg.keyboard.press("Enter")
        finished("0ms")
        pg.select_option("#off", "24")
        pg.select_option("#lag", "30")
        pg.click("#racebtn")
        expect(pg.locator("#progress")).to_have_text("3 rounds complete", timeout=11000)
        pg.click("[data-page=data]")
        view("reconnect.png", 1400, 885, True)
        pg.select_option("#machine", "linux")
        expect(pg.locator("#studyNotice")).to_contain_text("24 pairs")
        pg.click("#runSetup")
        expect(pg.locator("#studyNotice")).to_contain_text("6 pairs", timeout=12000)
        with pg.expect_download() as dl:
            pg.click("#saveSamples")
        assert len(dl.value.path().read_text().splitlines()) == 13
        pg.click("[data-study=recovery]")
        pg.select_option("#studyLag", "5")
        pg.select_option("#studyGap", "140")
        view("recovery.png", 1366, 900, True)
        pg.click("[data-study=peers]")
        pg.select_option("#payload", "768")
        view("hosts.png", 1366, 900, True)
        view("hosts-mobile.png", 390, 844, True)
        pg.click("[data-study=archive]")
        pg.select_option("#size", "768")
        pg.select_option("#delay", "0")
        assert (
            pg.locator("#speed tbody tr").count() == 7
            and pg.locator("#loss tbody tr").count() == 9
        )
        view("tables.png", 1366, 900, True)
        pg.click("[data-page=peer]")
        view("padmobile.png", 390, 844, True)
        pg.set_viewport_size({"width": 1380, "height": 855})
        expect(pg.locator("#c")).to_have_text("1")
        pad = pg.locator("#left").bounding_box()
        pg.check("#gap")

        def pos(x, y, steps=1):
            pg.mouse.move(
                pad["x"] + pad["width"] * x, pad["y"] + pad["height"] * y, steps=steps
            )

        pos(0.5, 0.5)
        pg.mouse.down()
        pos(0.26, 0.73, 12)
        pg.mouse.up()
        expect(pg.locator("#status")).to_contain_text("interruption applied")
        assert int(pg.locator("#drop").inner_text()) > 0
        print(
            "INTERRUPTED RELEASE",
            pg.locator("#status").inner_text(),
            pg.locator("#ms").inner_text(),
            "drops",
            pg.locator("#drop").inner_text(),
        )
        pg.screenshot(path=str(work / "release.png"))
        pg.mouse.down()
        pos(0.74, 0.29, 20)
        expect(pg.locator("#status")).to_contain_text("Preview received")
        pg.wait_for_timeout(180)
        assert int(pg.locator("#v").inner_text()) > int(pg.locator("#c").inner_text())
        view("live.png", 1380, 830, True)
        pg.mouse.up()
        expect(pg.locator("#status")).to_contain_text("Commit confirmed")
        pg.click("#reset")
        expect(pg.locator("#c")).to_have_text("1")
        pg.click("#try")
        expect(pg.locator("#c")).to_have_text("2")
        print(
            "RESET + SAMPLE",
            pg.locator("#status").inner_text(),
            pg.locator("#profile").inner_text(),
        )
        assert not errors, errors
        br.close()
finally:
    s.terminate()
    s.wait()
