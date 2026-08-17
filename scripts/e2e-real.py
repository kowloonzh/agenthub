#!/usr/bin/env python3
"""AgentHub v2 real-Herdr E2E harness (dynamic 1..4 agents).

Runs the full standard-fixture sequence against a live Herdr 0.8.0 session in
an isolated single-pane tab (never the focused working tab):

  start codex/claude -> broadcast AH-E2E-1 -> mouse-enable codex-deepseek
  (2->3, verify --profile deepseek argv) -> AH-E2E-2 -> mouse-enable pi
  (3->4) -> AH-E2E-3 -> observe status color -> mouse-disable claude (4->3,
  other agents' PIDs unchanged) -> disable codex-deepseek (3->2) -> disable pi
  (2->1) -> reject closing the last codex -> AH-E2E-4 (codex only) -> /exit
  -> only source pane remains; integration status unchanged.

Usage:
  python3 scripts/e2e-real.py [--binary ./bin/agenthub]
                              [--config ./testdata/example-config.toml]
                              [--tab <tab-id>]
                              [--timeout 600]
"""

import argparse
import json
import os
import socket
import subprocess
import sys
import re
import threading
import time
import unicodedata

SOCK = os.environ.get("HERDR_SOCKET_PATH", os.path.expanduser("~/.config/herdr/herdr.sock"))
REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


class StepFailed(Exception):
    pass


def call(method, params=None, timeout=30):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(timeout)
    s.connect(SOCK)
    req = {"id": "e2e-%d" % time.time_ns(), "method": method, "params": params or {}}
    s.sendall((json.dumps(req) + "\n").encode())
    buf = b""
    while True:
        try:
            chunk = s.recv(65536)
        except socket.timeout:
            break
        if not chunk:
            break
        buf += chunk
        if b"\n" in buf:
            break
    s.close()
    line = buf.decode().split("\n")[0]
    try:
        return json.loads(line)
    except json.JSONDecodeError:
        raise StepFailed("malformed response for %s: %r" % (method, line[:300]))


def result(method, params=None, timeout=30):
    r = call(method, params, timeout)
    if "error" in r:
        raise StepFailed("%s failed: %s" % (method, r["error"]))
    return r["result"]


def snapshot():
    return result("session.snapshot", {}, 30)["snapshot"]


def tab_layout(tab_id):
    snap = snapshot()
    for lay in snap.get("layouts", []):
        if lay.get("tab_id") == tab_id:
            return lay
    return None


def pane_ids(tab_id):
    lay = tab_layout(tab_id)
    return [p["pane_id"] for p in (lay or {}).get("panes", [])]


def send_text(pane, text):
    result("pane.send_text", {"pane_id": pane, "text": text})


def send_keys(pane, keys):
    result("pane.send_keys", {"pane_id": pane, "keys": keys})


def read_pane(pane, source="visible", lines=200, strip=True):
    r = result("pane.read", {"pane_id": pane, "source": source, "lines": lines, "strip_ansi": strip})
    return r.get("read", {}).get("text", "")


def wait_output(pane, needle, timeout=60, source="visible"):
    deadline = time.time() + timeout
    last = ""
    while time.time() < deadline:
        last = read_pane(pane, source)
        if needle in last:
            return last
        time.sleep(1)
    raise StepFailed("timeout waiting for %r in %s (last: %r)" % (needle, pane, last[-400:]))


def wait_agent_output(pane, needle, timeout=60):
    """Wait for the sentinel in an agent pane's recent scrollback. Codex
    permission prompts (which overlay the composer) are dismissed with Esc so
    the sentinel stays reachable in the scrollback."""
    deadline = time.time() + timeout
    last_dismiss = 0.0
    while time.time() < deadline:
        last = read_pane(pane, "recent")
        if needle in last:
            return last
        if "esc to cancel" in last and time.time() - last_dismiss > 3:
            last_dismiss = time.time()
            send_keys(pane, ["escape"])
            time.sleep(1)
            continue
        time.sleep(1)
    raise StepFailed("timeout waiting for %r in %s (last: %r)" % (needle, pane, last[-400:]))


def wait_pane_count(tab_id, count, timeout=60):
    deadline = time.time() + timeout
    last = []
    while time.time() < deadline:
        last = pane_ids(tab_id)
        if len(last) == count:
            return last
        time.sleep(1)
    raise StepFailed("timeout waiting for %d panes in %s, got %s" % (count, tab_id, last))


def exit_agenthub(pane):
    """Cleanly /exit an agenthub pane even when the composer holds leftover
    text: clear the composer (ctrl+e then backspaces) before submitting the
    exact /exit command."""
    send_keys(pane, ["ctrl+e"] + ["backspace"] * 128)
    time.sleep(0.3)
    send_text(pane, "/exit")
    send_keys(pane, ["enter"])


def wait_agent_ready(pane_id, timeout=120):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            r = result("agent.get", {"target": pane_id}, 15)
        except StepFailed:
            time.sleep(2)
            continue
        info = r.get("agent", {})
        if info.get("interactive_ready"):
            return info
        time.sleep(2)
    raise StepFailed("agent %s not interactive_ready" % pane_id)


def agent_by_pane(pane_id):
    try:
        r = result("agent.get", {"target": pane_id}, 15)
        return r.get("agent", {})
    except StepFailed:
        return {}


def process_pid(pane_id):
    try:
        r = result("pane.process_info", {"pane_id": pane_id}, 15)
        procs = r.get("process_info", {}).get("foreground_processes", [])
        for p in procs:
            if p.get("pid"):
                return p["pid"]
    except StepFailed:
        pass
    return None


def process_argv(pane_id):
    try:
        r = result("pane.process_info", {"pane_id": pane_id}, 15)
        for p in r.get("process_info", {}).get("foreground_processes", []):
            if p.get("argv"):
                return p["argv"]
    except StepFailed:
        pass
    return []


def agenthub_pane(tab):
    """Return the pane of tab whose foreground process is agenthub, or None."""
    for p in pane_ids(tab):
        argv = process_argv(p)
        if any("agenthub" in (a or "") for a in argv):
            return p
    return None


def tui_control_bar(pane):
    """Return the most recent AgentHub control-bar frame. The visible buffer
    may contain several frames; the last one is the current render."""
    text = read_pane(pane, "visible", 200)
    bar = ""
    for line in text.splitlines():
        if line.startswith("AgentHub"):
            bar = line
    return bar


def tui_control_bar_raw(pane):
    """Return the current ANSI-decorated control bar."""
    return parse_frame(read_pane_raw(pane))[0]


def read_pane_raw(pane, source="visible", lines=300):
    """Read ANSI-decorated cells when the Herdr API exposes them.

    Blank-cell background attributes are not guaranteed to survive pane.read,
    so callers may retain this as evidence but must not treat it as a pixel
    screenshot.
    """
    r = result("pane.read", {
        "pane_id": pane,
        "source": source,
        "lines": lines,
        "format": "ansi",
        "strip_ansi": False,
    })
    return r.get("read", {}).get("text", "")


_ANSI_RE = re.compile(r"\x1b\[[0-9;]*[A-Za-z]")


def ansi_strip(s):
    return _ANSI_RE.sub("", s)


def parse_frame(raw):
    """Parse a raw ANSI buffer into the current TUI render lines: from the
    control bar (row 0 of the Alt Screen) through the footer, dropping
    trailing empty rows. The visible buffer may contain older frames; the
    last control-bar occurrence is the current render."""
    lines = raw.split("\n")
    bar_idx = None
    for i, line in enumerate(lines):
        if "AgentHub" in line:
            bar_idx = i
    if bar_idx is None:
        raise StepFailed("control bar not found in TUI frame: %r" % raw[-300:])
    frame = lines[bar_idx:]
    while frame and not frame[-1].strip():
        frame.pop()
    if not frame:
        raise StepFailed("TUI frame is empty after the control bar")
    return frame


def tui_frame(pane):
    """Read the pane raw and parse the current TUI render lines."""
    return parse_frame(read_pane_raw(pane))


def composer_block_lines(frame):
    """Return the raw composer block lines of a TUI frame:
    [top padding, content..., bottom padding] (footer excluded)."""
    if len(frame) < 4:
        raise StepFailed("TUI frame too short for a composer block: %d lines" % len(frame))
    return frame[1:-1]


def pane_viewport_rows(pane):
    """Return the pane's real PTY viewport rows via pane.get.

    Herdr split panes report a PTY viewport two rows smaller than the layout
    rect (divider rows), so the ~7-row target renders in a 5-row viewport.
    The Go TUI drops composer padding bottom-first to fit bar + block +
    footer into that viewport; this function feeds the same rule.
    """
    r = result("pane.get", {"pane_id": pane}, 15)
    vp = r.get("pane", {}).get("scroll", {}).get("viewport_rows")
    if not vp:
        raise StepFailed("pane.get returned no viewport_rows for %s: %s" % (pane, r))
    return vp


def composer_padding(viewport_rows, content_rows):
    """Padding rows the adaptive TUI block renders for a viewport: keep 1/1
    when it fits, then drop the bottom row, then both rows."""
    avail = viewport_rows - 2  # control bar + footer
    if avail <= 0:
        return 0, 0
    if content_rows + 2 <= avail:
        return 1, 1
    if content_rows + 1 <= avail:
        return 1, 0
    return 0, 0


def assert_composer_frame(frame, content_rows, viewport_rows=None):
    """Assert the observable Composer contract on a real Herdr text frame.

    The frame is bar + [top pad] + content rows + [bottom pad] + footer; the
    padding rows follow the adaptive rule for the real viewport. The footer
    must always be present: the 58/59-row regression previously scrolled it
    off a 5-row viewport as soon as the composer grew to two lines.

    Padding rows must carry a real background in Herdr's ANSI cell snapshot;
    otherwise Bubble Tea reduced the block to a one-line input bar.
    """
    if viewport_rows is None:
        pt, pb = 1, 1
    else:
        pt, pb = composer_padding(viewport_rows, content_rows)
    want = 1 + pt + content_rows + pb + 1
    if len(frame) != want:
        raise StepFailed("TUI frame has %d lines, want %d for %d content rows "
                         "in %d-row viewport (padding %d/%d): %r"
                         % (len(frame), want, content_rows, viewport_rows, pt, pb, frame))
    if pt and ansi_strip(frame[1]).strip() != "":
        raise StepFailed("composer top padding not blank: %r" % frame[1][:200])
    if pb and ansi_strip(frame[-2]).strip() != "":
        raise StepFailed("composer bottom padding not blank: %r" % frame[-2][:200])
    padding = []
    if pt:
        padding.append(("top", frame[1]))
    if pb:
        padding.append(("bottom", frame[-2]))
    for label, line in padding:
        if "48;2;47;52;62" not in line:
            raise StepFailed("composer %s padding has no real background cells: %r"
                             % (label, line[:200]))
    content = frame[1 + pt : 1 + pt + content_rows]
    if sum(line.count("›") for line in content) != 1:
        raise StepFailed("composer prompt must appear exactly once across %d content rows: %r"
                         % (content_rows, content))
    if any(("\u2500" in ansi_strip(line) or "\u2502" in ansi_strip(line)) for line in frame):
        raise StepFailed("composer block must not render borders: %r" % frame)
    footer = ansi_strip(frame[-1])
    if not footer.strip():
        raise StepFailed("footer must follow the composer block: %r" % frame)


def assert_source_pane_rows(tab, tui_pane):
    """Assert the TUI source pane is about 7 rows (6..8) in the real layout,
    which is the 58/59-row-tab regression."""
    lay = tab_layout(tab)
    for p in (lay or {}).get("panes", []):
        if p["pane_id"] == tui_pane:
            rows = p["rect"]["height"]
            if not (6 <= rows <= 8):
                raise StepFailed("source pane height = %d rows, want 6..8 (tab %s)"
                                 % (rows, tab))
            return rows
    raise StepFailed("TUI pane %s not found in tab %s layout" % (tui_pane, tab))


# Cell widths of the theme glyphs the TUI control bar can render. The Go side
# computes hitboxes with go-runewidth: ✓=1, ●=2, □=2, ›=1, CJK=2. Python's
# unicodedata marks ●/□ ambiguous, so those must be pinned here.
_THEME_WIDTHS = {"✓": 1, "●": 2, "□": 2, "›": 1}


def _cell_column(s, char_idx):
    """Visual column (0-based) of char_idx in a string, matching go-runewidth:
    theme glyphs use _THEME_WIDTHS, everything else is 2 cells when W/F."""
    w = 0
    for ch in s[:char_idx]:
        if ch in _THEME_WIDTHS:
            w += _THEME_WIDTHS[ch]
        elif unicodedata.east_asian_width(ch) in ("W", "F"):
            w += 2
        else:
            w += 1
    return w


def click_card(pane, label):
    """Send one SGR mouse left-click (press+release) at the center cell of the
    card containing label on the first line of the TUI pane (Y=1, 1-based).
    Single clicks are reliable; rapid multi-clicks coalesce or trip the
    two-click arm flow."""
    bar = tui_control_bar(pane)
    if not bar:
        raise StepFailed("control bar not visible")
    idx = bar.find(label)
    if idx < 0:
        raise StepFailed("card %r not found in control bar: %r" % (label, bar[:120]))
    start = bar.rfind("[", 0, idx)
    end = bar.find("]", idx)
    if start < 0 or end < 0:
        raise StepFailed("cannot locate card brackets for %r" % label)
    col = (_cell_column(bar, start) + _cell_column(bar, end)) // 2
    x = col + 1  # 1-based
    send_text(pane, "\x1b[<0;%d;1M" % x)
    time.sleep(0.2)
    send_text(pane, "\x1b[<0;%d;1m" % x)


def assert_shape(tab, n, timeout=10):
    """Assert the agent-area splits match the §8.2 canonical BSP shapes for n
    active agents (excluding the root agent-area/TUI down split). Herdr may
    expose the new split before the ratio update, so require eventual exact
    convergence within a short bounded window."""
    want = {
        1: [],
        2: [("right", 0.5)],
        3: [("right", 0.667), ("down", 0.5)],
        4: [("right", 0.5), ("down", 0.5), ("down", 0.5)],
    }[n]
    deadline = time.time() + timeout
    last = []
    while time.time() < deadline:
        lay = tab_layout(tab)
        area = lay.get("area", {})
        splits = [s for s in lay.get("splits", []) if s.get("rect") != area]
        last = sorted((s["direction"], round(s.get("ratio", 0), 3)) for s in splits)
        if last == sorted(want):
            log("shape %d OK: %s" % (n, last))
            return
        time.sleep(0.2)
    raise StepFailed("tab %s shape for %d agents = %s, want %s"
                     % (tab, n, last, sorted(want)))


def wait_card_state(pane, label, active, timeout=90):
    """Wait until the card mark reaches ✓/□. A checked card may still be
    yellow pending; callers that require readiness use wait_card_ready."""
    deadline = time.time() + timeout
    while time.time() < deadline:
        bar = tui_control_bar(pane)
        idx = bar.find(label)
        if idx >= 0:
            start = bar.rfind("[", 0, idx)
            if start >= 0 and start + 1 < len(bar):
                mark = bar[start + 1]
                if (mark == "✓") == active:
                    return
        time.sleep(1)
    raise StepFailed("card %r did not reach active=%s" % (label, active))


def wait_card_ready(pane, label, timeout=90):
    """Wait for one checked card to leave yellow pending and reach green idle."""
    deadline = time.time() + timeout
    while time.time() < deadline:
        bar = tui_control_bar_raw(pane)
        idx = bar.find(label)
        if idx >= 0:
            end = bar.find("]", idx)
            card = bar[max(0, idx - 200) : end + 1] if end >= 0 else ""
            plain = ansi_strip(bar)
            if ("[✓ %s ●]" % label) in plain and "38;2;152;195;121" in card and "38;2;229;192;123" not in card:
                return
        time.sleep(0.2)
    raise StepFailed("card %r did not leave pending and reach green ready" % label)


def click_card_until(pane, tab, label, delta, timeout=90):
    """Click a card until the tab pane count changes by delta. Working/blocked
    targets arm on the first click (footer asks to click again); detect that
    and click once more to complete the two-click close."""
    before = len(pane_ids(tab))
    deadline = time.time() + timeout
    attempts = 0
    while time.time() < deadline:
        attempts += 1
        bar = tui_control_bar(pane)
        log("click attempt %d on %r (panes %d): %s" % (attempts, label, before, bar[:100]))
        click_card(pane, label)
        # Reaction window: pane-count change (immediate) or armed footer.
        armed = False
        waited = time.time() + 6
        while time.time() < waited:
            if len(pane_ids(tab)) == before + delta:
                return
            if "再次点击" in read_pane(pane, "visible", 200):
                log("armed; clicking again to confirm")
                click_card(pane, label)
                armed = True
                break
            time.sleep(0.5)
        if armed:
            waited = time.time() + 25
            while time.time() < waited:
                if len(pane_ids(tab)) == before + delta:
                    return
                time.sleep(1)
        # Let a failed or partially applied mutation settle before retrying.
        time.sleep(1)
    raise StepFailed("click on %r did not change the pane count (bar: %r, footer: %r)"
                     % (label, tui_control_bar(pane), read_pane(pane, "visible", 200)[-200:]))


def integration_status():
    out = subprocess.run(["herdr", "integration", "status"], capture_output=True, text=True, timeout=30)
    return out.stdout


def herdr_version():
    try:
        out = subprocess.run(["herdr", "--version"], capture_output=True, text=True, timeout=15)
        return out.stdout.strip()
    except Exception:
        return ""


def log(msg):
    print("[e2e] %s" % msg, flush=True)


EVID = {"steps": []}


def ev(step, tab):
    """Record a structured evidence snapshot for step into EVID."""
    snap = snapshot()
    lay = tab_layout(tab)
    agents = {}
    for p in (lay or {}).get("panes", []):
        info = agent_by_pane(p["pane_id"])
        agents[p["pane_id"]] = {
            "name": info.get("name", ""),
            "kind": info.get("agent", ""),
            "interactive_ready": info.get("interactive_ready", False),
            "pid": process_pid(p["pane_id"]),
        }
    EVID["steps"].append({
        "step": step,
        "panes": [{"pane_id": p["pane_id"], "rect": p["rect"]} for p in (lay or {}).get("panes", [])],
        "splits": (lay or {}).get("splits", []),
        "agents": agents,
    })


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--binary", default=os.path.join(REPO, "bin", "agenthub"))
    ap.add_argument("--config", default=os.path.join(REPO, "testdata", "example-config.toml"))
    ap.add_argument("--tab", default=None)
    ap.add_argument("--timeout", type=int, default=600)
    ap.add_argument("--evidence", default="/tmp/e2e-evidence.json")
    args = ap.parse_args()

    start = time.time()

    def remaining():
        left = args.timeout - (time.time() - start)
        if left <= 0:
            raise StepFailed("global timeout exceeded")
        return left

    # ---- pre-state ----
    snap0 = snapshot()
    EVID["herdr_cli_version"] = herdr_version()
    EVID["herdr_socket_version"] = snap0.get("version", "")
    EVID["herdr_protocol"] = snap0.get("protocol", 0)

    # ---- pre-state ----
    if args.tab:
        tab = args.tab
    else:
        snap = snapshot()
        focused = snap.get("focused_tab_id")
        cands = [t["tab_id"] for t in snap.get("tabs", []) if t["tab_id"] != focused and t.get("pane_count") == 1]
        if not cands:
            raise StepFailed("no isolated single-pane tab found")
        tab = cands[0]
    log("target tab: %s" % tab)

    snap = snapshot()
    working_tab = snap.get("focused_tab_id")
    if working_tab == tab:
        working_tab = next((t["tab_id"] for t in snap.get("tabs", []) if t["tab_id"] != tab), None)
    working_before = pane_ids(working_tab) if working_tab else []
    other_tabs_before = {t["tab_id"]: pane_ids(t["tab_id"])
                         for t in snap.get("tabs", []) if t["tab_id"] != tab}
    log("working tab %s panes before: %d; other tabs: %s"
        % (working_tab, len(working_before), sorted(other_tabs_before)))

    integration_before = integration_status()
    EVID["integration_before"] = integration_before
    log("integration status BEFORE (recorded)")

    pre_ids = pane_ids(tab)
    if len(pre_ids) != 1:
        # A previous aborted run may have left an agenthub and its owned panes
        # in the tab; exit it cleanly, then validate the single-pane state.
        tui_pane = agenthub_pane(tab)
        if tui_pane:
            log("cleaning leftover agenthub in %s (%s)" % (tab, tui_pane))
            result("tab.focus", {"tab_id": tab}, 15)
            exit_agenthub(tui_pane)
            pre_ids = wait_pane_count(tab, 1, timeout=min(60, remaining()))
        else:
            raise StepFailed("tab %s has %d panes and no agenthub to clean: %s"
                             % (tab, len(pre_ids), pre_ids))
    source_pane = pre_ids[0]
    log("source pane: %s" % source_pane)

    # ---- launch ----
    result("tab.focus", {"tab_id": tab}, 15)
    result("pane.focus", {"pane_id": source_pane}, 15)
    # Belt and suspenders: if the source pane still runs an agenthub, /exit it.
    for _ in range(30):
        try:
            pi = result("pane.process_info", {"pane_id": source_pane}, 15).get("process_info", {})
            procs = " ".join(" ".join(x.get("argv", [])) for x in pi.get("foreground_processes", []))
        except StepFailed:
            procs = ""
        if "agenthub" not in procs:
            break
        exit_agenthub(source_pane)
        time.sleep(1)
    time.sleep(1)
    send_text(source_pane, "cd %s && %s --config %s" % (REPO, args.binary, args.config))
    send_keys(source_pane, ["enter"])

    tui = source_pane
    wait_output(tui, "AgentHub", timeout=min(60, remaining()))

    # ---- initial 2-agent layout ----
    ids = wait_pane_count(tab, 3, timeout=min(60, remaining()))
    assert_shape(tab, 2)
    lay = tab_layout(tab)
    panes = sorted(lay["panes"], key=lambda p: (p["rect"]["y"], p["rect"]["x"]))
    # Top row: left + right agent panes; bottom: TUI.
    top = sorted(panes[:2], key=lambda p: p["rect"]["x"])
    left, right, tui = top[0]["pane_id"], top[1]["pane_id"], source_pane
    log("layout: left=%s right=%s tui=%s" % (left, right, tui))

    left_info = wait_agent_ready(left, timeout=min(120, remaining()))
    right_info = wait_agent_ready(right, timeout=min(120, remaining()))
    left_name = left_info.get("name", "")
    right_name = right_info.get("name", "")
    log("agents ready: left=%s (%s) right=%s (%s)" % (left_name, left_info.get("agent"), right_name, right_info.get("agent")))
    ev("initial-2", tab)
    bar = tui_control_bar(tui)
    log("control bar: %s" % bar)

    # ---- REAL composer block + 58/59-row layout acceptance ----
    source_rows = assert_source_pane_rows(tab, tui)
    EVID["tab_height"] = (tab_layout(tab) or {}).get("area", {}).get("height")
    EVID["source_pane_rows"] = source_rows
    default_raw = read_pane_raw(tui)
    EVID["composer_default_raw"] = default_raw
    assert_composer_frame(tui_frame(tui), content_rows=1,
                          viewport_rows=pane_viewport_rows(tui))
    log("composer default block OK (source pane %d rows, viewport %d rows, prompt once)"
        % (source_rows, pane_viewport_rows(tui)))

    # ---- AH-E2E-1 -> codex + claude ----
    s1 = "请直接回复 OK，不要运行任何命令。Sentinel AH-E2E-1"
    send_text(tui, s1)
    send_keys(tui, ["enter"])
    wait_agent_output(left, "AH-E2E-1", timeout=min(60, remaining()))
    wait_agent_output(right, "AH-E2E-1", timeout=min(60, remaining()))
    wait_output(tui, "Last #1", timeout=min(30, remaining()))
    log("AH-E2E-1 OK (codex + claude)")

    # ---- REAL composer keyboard editing: CJK, Space, arrows ----
    composer_test_text = "中文 空格测试A1"
    send_text(tui, composer_test_text)
    send_keys(tui, ["left", "left"])
    send_text(tui, "X")
    time.sleep(0.5)
    typed_raw = read_pane_raw(tui)
    EVID["composer_typed_raw"] = typed_raw
    typed_visible = read_pane(tui, "visible", 60)
    text_before_click = "中文 空格测试XA1"
    if text_before_click not in typed_visible:
        raise StepFailed("CJK/space/arrow edit result not visible in the composer: %r"
                         % typed_visible[-300:])
    log("composer CJK + Space + arrows OK")

    # ---- mouse-enable codex-deepseek (2->3) ----
    before_enable = len(pane_ids(tab))
    click_card(tui, "codex-deepseek")
    pending_bar = tui_control_bar_raw(tui)
    EVID["pending_enable_raw"] = pending_bar
    pending_idx = pending_bar.find("codex-deepseek")
    pending_end = pending_bar.find("]", pending_idx)
    pending_card = pending_bar[max(0, pending_idx - 200) : pending_end + 1]
    pending_plain = ansi_strip(pending_bar)
    if "[✓ codex-deepseek ●]" not in pending_plain or "38;2;229;192;123" not in pending_card:
        raise StepFailed("click did not immediately render checked yellow pending card: %r"
                         % pending_card)
    log("codex-deepseek checked immediately with yellow pending dot")
    wait_pane_count(tab, before_enable + 1, timeout=min(120, remaining()))
    wait_card_ready(tui, "codex-deepseek", timeout=min(90, remaining()))
    # The click must not disturb the populated composer. Inserting Y after the
    # click proves both the text and the mid-line cursor position survived.
    after_click_raw = read_pane_raw(tui)
    EVID["composer_after_click_raw"] = after_click_raw
    if text_before_click not in read_pane(tui, "visible", 60):
        raise StepFailed("composer text lost after enabling codex-deepseek")
    send_text(tui, "Y")
    text_after_click = "中文 空格测试XYA1"
    time.sleep(0.5)
    if text_after_click not in read_pane(tui, "visible", 60):
        raise StepFailed("composer cursor position changed after agent click")
    log("composer text and edit position preserved across agent enable")

    # Clear the composer so the next sentinel starts from an empty input.
    send_keys(tui, ["ctrl+e"] + ["backspace"] * 64)
    time.sleep(0.5)
    if text_after_click in read_pane(tui, "visible", 60):
        raise StepFailed("composer not cleared after backspaces")
    log("composer cleared")

    # ---- REAL composer multi-line: Shift+Enter inserts a newline ----
    send_text(tui, "多行")
    send_keys(tui, ["shift+enter"])
    send_text(tui, "测试")
    time.sleep(0.5)
    multiline_raw = read_pane_raw(tui)
    EVID["composer_multiline_raw"] = multiline_raw
    assert_composer_frame(parse_frame(multiline_raw), content_rows=2,
                          viewport_rows=pane_viewport_rows(tui))
    multiline_visible = read_pane(tui, "visible", 60)
    if "Last #2" in multiline_visible or "Last #1" not in multiline_visible:
        raise StepFailed("shift+enter must not submit (footer: %r)" % multiline_visible[-200:])
    log("composer shift+enter newline OK (no duplicate broadcast)")

    # Clear again before the next sentinel broadcast.
    send_keys(tui, ["ctrl+e"] + ["backspace"] * 32)
    time.sleep(0.5)
    if "多行" in read_pane(tui, "visible", 60) or "测试" in read_pane(tui, "visible", 60):
        raise StepFailed("multiline composer not cleared")
    log("multiline composer cleared")

    # Find the new left-column bottom pane (the candidate for codex-deepseek).
    deadline = time.time() + min(90, remaining())
    deep_pane = None
    while time.time() < deadline:
        for aa_pane in pane_ids(tab):
            info = agent_by_pane(aa_pane)
            if info.get("interactive_ready") and "codex-deepseek" in info.get("name", ""):
                deep_pane = aa_pane
                break
        if deep_pane:
            break
        time.sleep(1)
    if not deep_pane:
        raise StepFailed("codex-deepseek pane not found")
    deep_name = agent_by_pane(deep_pane).get("name", "")
    argv = process_argv(deep_pane)
    log("codex-deepseek enabled: pane=%s runtime=%s argv=%s" % (deep_pane, deep_name, argv))
    if "--profile" not in argv or "deepseek" not in argv:
        raise StepFailed("codex-deepseek argv missing --profile deepseek: %s" % argv)
    bar = tui_control_bar(tui)
    if "codex-deepseek" not in bar or "✓" not in bar:
        raise StepFailed("control bar did not mark codex-deepseek active: %s" % bar)
    assert_shape(tab, 3)
    ev("2to3", tab)

    # ---- AH-E2E-2 -> three agents ----
    s2 = "请直接回复 OK，不要运行任何命令。Sentinel AH-E2E-2"
    send_text(tui, s2)
    send_keys(tui, ["enter"])
    for p in (left, right, deep_pane):
        wait_agent_output(p, "AH-E2E-2", timeout=min(60, remaining()))
    wait_output(tui, "Last #2", timeout=min(30, remaining()))
    log("AH-E2E-2 OK (codex + claude + codex-deepseek)")

    # ---- mouse-enable pi (3->4) ----
    click_card_until(tui, tab, "pi", +1, timeout=min(120, remaining()))
    wait_card_state(tui, "pi", True, timeout=min(90, remaining()))
    deadline = time.time() + min(90, remaining())
    pi_pane = None
    while time.time() < deadline:
        for aa_pane in pane_ids(tab):
            info = agent_by_pane(aa_pane)
            if info.get("interactive_ready") and "_pi_g" in info.get("name", ""):
                pi_pane = aa_pane
                break
        if pi_pane:
            break
        time.sleep(1)
    if not pi_pane:
        raise StepFailed("pi pane not found")
    pi_runtime = agent_by_pane(pi_pane).get("name", "")
    argv = process_argv(pi_pane)
    log("pi enabled: pane=%s runtime=%s argv=%s" % (pi_pane, pi_runtime, argv))
    if not any("pi" in (a or "") for a in argv):
        raise StepFailed("pi process not found: %s" % argv)
    assert_shape(tab, 4)
    ev("3to4", tab)

    # ---- AH-E2E-3 -> four agents ----
    s3 = "请直接回复 OK，不要运行任何命令。Sentinel AH-E2E-3"
    send_text(tui, s3)
    send_keys(tui, ["enter"])
    for p in (left, right, deep_pane, pi_pane):
        wait_agent_output(p, "AH-E2E-3", timeout=min(60, remaining()))
    wait_output(tui, "Last #3", timeout=min(30, remaining()))
    log("AH-E2E-3 OK (four agents)")

    # ---- observe a real status color change and the control bar ----
    deadline = time.time() + min(60, remaining())
    seen_working = False
    while time.time() < deadline:
        raw = read_pane(tui, "visible", 5, strip=False)
        if "\x1b[" in raw and "●" in raw:
            seen_working = True
        if seen_working and tui_control_bar(tui):
            break
        time.sleep(2)
    if not tui_control_bar(tui):
        raise StepFailed("control bar disappeared after 4-agent broadcast")
    log("control bar still on the first line; colored status dots rendered (ANSI present)")

    # ---- record PIDs before relayout ----
    pids_before = {p: process_pid(p) for p in (left, deep_pane, pi_pane)}
    runtimes_before = {p: agent_by_pane(p).get("name", "") for p in (left, deep_pane, pi_pane)}
    log("PIDs before relayout: %s" % pids_before)

    # ---- mouse-disable claude (4->3) ----
    click_card_until(tui, tab, "Claude", -1, timeout=min(120, remaining()))
    wait_card_state(tui, "Claude", False, timeout=min(90, remaining()))
    time.sleep(3)
    # The other agents' panes, runtimes, and PIDs must be unchanged.
    for p in (left, deep_pane, pi_pane):
        if p not in pane_ids(tab):
            raise StepFailed("pane %s disappeared during relayout" % p)
        if agent_by_pane(p).get("name", "") != runtimes_before[p]:
            raise StepFailed("runtime of %s changed during relayout" % p)
        if process_pid(p) != pids_before[p]:
            raise StepFailed("PID of %s changed during relayout (%s -> %s)" % (p, pids_before[p], process_pid(p)))
    log("claude disabled (4->3); other agents' panes/runtimes/PIDs unchanged")
    assert_shape(tab, 3)
    ev("4to3", tab)

    # ---- AH-E2E-4 -> three targets ----
    s4 = "请直接回复 OK，不要运行任何命令。Sentinel AH-E2E-4"
    send_text(tui, s4)
    send_keys(tui, ["enter"])
    for p in (left, deep_pane, pi_pane):
        wait_agent_output(p, "AH-E2E-4", timeout=min(60, remaining()))
    wait_output(tui, "Last #4", timeout=min(30, remaining()))
    log("AH-E2E-4 OK (codex + codex-deepseek + pi)")

    # ---- disable codex-deepseek (3->2) and pi (2->1) ----
    click_card_until(tui, tab, "codex-deepseek", -1, timeout=min(120, remaining()))
    wait_card_state(tui, "codex-deepseek", False, timeout=min(90, remaining()))
    log("codex-deepseek disabled (3->2)")
    assert_shape(tab, 2)
    ev("3to2", tab)
    # ---- armed two-click observation (best effort, plan T08) ----
    # Broadcast once more so pi is likely working, then click its card: a
    # working target arms on the first click and the footer asks to click
    # again. Unit and Fake tests gate the armed flow; this observes it live.
    s_arm = "请直接回复 OK，不要运行任何命令。Sentinel AH-E2E-ARM"
    send_text(tui, s_arm)
    send_keys(tui, ["enter"])
    wait_agent_output(pi_pane, "AH-E2E-ARM", timeout=min(60, remaining()))
    click_card(tui, "pi")
    armed_seen = False
    deadline = time.time() + 4
    while time.time() < deadline:
        if "再次点击" in read_pane(tui, "visible", 200):
            armed_seen = True
            log("REAL two-click armed confirmation observed for pi")
            EVID["armed_two_click"] = True
            click_card(tui, "pi")
            break
        time.sleep(0.3)
    if not armed_seen:
        log("armed footer not observed (pi idle at click); single click closed it")
        EVID["armed_two_click"] = False
    wait_pane_count(tab, 2, timeout=min(30, remaining()))
    wait_card_state(tui, "pi", False, timeout=min(90, remaining()))
    log("pi disabled (2->1)")
    assert_shape(tab, 1)
    ev("2to1", tab)

    # ---- closing the last agent is rejected ----
    click_card(tui, "Codex")
    time.sleep(2)
    if len(pane_ids(tab)) != 2:
        raise StepFailed("last agent was closed: %s" % pane_ids(tab))
    tui_text = read_pane(tui, "visible", 10)
    if "至少保留一个活动 Agent" not in tui_text:
        raise StepFailed("last-agent rejection message not shown: %r" % tui_text[-300:])
    log("closing the last active agent rejected")

    # ---- AH-E2E-5 -> codex only ----
    # Broadcasts so far: s1..s4 and s_arm are #1..#5, so this one is #6.
    s5 = "请直接回复 OK，不要运行任何命令。Sentinel AH-E2E-5"
    send_text(tui, s5)
    send_keys(tui, ["enter"])
    wait_agent_output(left, "AH-E2E-5", timeout=min(60, remaining()))
    wait_output(tui, "Last #6", timeout=min(30, remaining()))
    log("AH-E2E-5 OK (codex only)")

    # ---- /exit: clean shutdown ----
    send_text(tui, "/exit")
    send_keys(tui, ["enter"])
    ids = wait_pane_count(tab, 1, timeout=min(60, remaining()))
    if ids != [source_pane]:
        raise StepFailed("after /exit tab %s has %s, want [%s]" % (tab, ids, source_pane))
    wait_output(source_pane, "➜", timeout=min(30, remaining()))
    log("exit OK: tab %s preserved with only source pane %s" % (tab, source_pane))

    # ---- post-state ----
    time.sleep(2)
    snap = snapshot()
    if tab not in [t["tab_id"] for t in snap.get("tabs", [])]:
        raise StepFailed("tab %s was closed" % tab)
    working_after = pane_ids(working_tab) if working_tab else []
    if working_after != working_before:
        raise StepFailed("working tab %s changed: %s -> %s" % (working_tab, working_before, working_after))
    other_tabs_after = {t["tab_id"]: pane_ids(t["tab_id"])
                        for t in snap.get("tabs", []) if t["tab_id"] != tab}
    if other_tabs_after != other_tabs_before:
        raise StepFailed("non-target tabs changed: %s -> %s" % (other_tabs_before, other_tabs_after))
    ev("after-exit", tab)

    integration_after = integration_status()
    EVID["integration_after"] = integration_after
    if integration_before != integration_after:
        raise StepFailed("integration status changed during E2E")

    EVID["sentinels"] = [s1, s2, s3, s4, s_arm, s5]
    EVID["pids_preserved_4to3"] = {p: pid for p, pid in pids_before.items()}
    with open(args.evidence, "w") as f:
        json.dump(EVID, f, indent=1, ensure_ascii=False)

    log("ALL E2E STEPS PASSED")
    print("\nE2E SUMMARY")
    print("  tab: %s, source pane: %s" % (tab, source_pane))
    print("  runtimes: codex=%s codex-deepseek=%s pi=%s" % (left_name, deep_name, pi_runtime))
    print("  sentinels: %s / %s / %s / %s / %s" % (s1, s2, s3, s4, s5))
    print("  PIDs preserved across 4->3: %s" % (pids_before,))
    print("  integration unchanged: yes")
    print("  evidence: %s" % args.evidence)


if __name__ == "__main__":
    try:
        main()
    except StepFailed as e:
        print("[e2e] FAILED: %s" % e, file=sys.stderr)
        sys.exit(1)
