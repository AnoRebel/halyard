"""Render brand/banner.gif, the animated README banner.

A transfer between two devices hoists the sail: chunks cross the link, the
connection drops, the transfer resumes over another route, and the last chunk
raises the sail to the top.

    python3 brand/banner.py

Needs Pillow, ffmpeg, and fontconfig's fc-match finding the GeistMono Nerd
Font (https://github.com/ryanoasis/nerd-fonts); it stops if the font is missing.
"""

import math
import pathlib
import subprocess
import sys
import tempfile

from PIL import Image, ImageDraw, ImageFont

W, H, S = 800, 260, 2  # output size; drawn at S times and scaled down
FPS, FRAMES = 25, 150
CHUNKS, FIRST = 16, 10  # chunks in the transfer; how many before the drop

BG = (14, 26, 36)
LINE = (44, 62, 78)
TEXT = (230, 237, 243)
MUTED = (125, 139, 153)
ACCENT = (31, 111, 168)
PACKET = (92, 172, 226)
SAIL = (242, 245, 248)
WARN = (226, 160, 92)

OUT = pathlib.Path(__file__).with_name("banner.gif")


def font(style: str, size: int) -> ImageFont.FreeTypeFont:
    path = subprocess.run(
        ["fc-match", "-f", "%{file}", f"GeistMono Nerd Font:style={style}"],
        capture_output=True, text=True, check=True,
    ).stdout
    if "GeistMono" not in path:  # fc-match falls back to any font instead of failing
        sys.exit(f"GeistMono Nerd Font not found (fc-match gave {path or 'nothing'})")
    return ImageFont.truetype(path, size * S)


WORD = font("SemiBold", 46)
SMALL = font("Regular", 15)
TINY = font("Regular", 13)


def ease(x: float) -> float:
    x = min(max(x, 0.0), 1.0)
    return x * x * (3 - 2 * x)


def mix(a, b, t):
    return tuple(round(p + (q - p) * t) for p, q in zip(a, b))


# Timeline, as fractions of the loop: when chunk i leaves, and how long it flies.
FLY = 0.075
START = [0.03 + i * 0.038 for i in range(FIRST)] + [
    0.56 + i * 0.042 for i in range(CHUNKS - FIRST)
]
DROP = (START[FIRST - 1] + FLY, 0.56)
DONE = START[-1] + FLY
FADE = 0.93


def frame(t: float) -> Image.Image:
    im = Image.new("RGB", (W * S, H * S), BG)
    d = ImageDraw.Draw(im)

    def p(*xy):
        return [v * S for v in xy]

    arrived = sum(1 for s in START if t >= s + FLY)
    fade = 1 - ease((t - FADE) / (1 - FADE))  # clears the progress before the loop
    progress = arrived / CHUNKS * fade
    dropped = DROP[0] <= t < DROP[1]

    # The mark: mast, base, and two sails hoisted by the progress.
    mx, top, base = 118, 46, 206
    d.line(p(mx, top - 6, mx, base), fill=MUTED, width=3 * S)
    d.line(p(46, base + 12, 196, base + 12), fill=SAIL, width=4 * S)
    head = base - (base - top) * ease(progress) if progress else base
    jib = base - (base - top - 22) * ease(progress) if progress else base
    if base - head > 1:
        d.polygon(p(mx - 4, head, mx - 4, base, mx - 70, base), fill=SAIL)
        d.polygon(p(mx + 6, jib, mx + 6, base, mx + 74, base), fill=mix(BG, SAIL, 0.7))
    # The halyard: the line from the head of the sail up to the masthead.
    d.line(p(mx - 5, head, mx - 5, top - 6), fill=PACKET, width=S)

    x0 = 262
    d.text(p(x0, 22), "halyard", font=WORD, fill=TEXT)
    d.text(p(x0 + 2, 82), "encrypted, resumable transfers", font=SMALL, fill=MUTED)

    # The link between two devices, with the route it uses.
    ly, a, b = 140, x0 + 74, 760 - 84
    d.text(p(x0, ly - 10), "laptop", font=TINY, fill=TEXT)
    d.text(p(b + 14, ly - 10), "desktop", font=TINY, fill=TEXT)
    for x in (a, b):
        d.ellipse(p(x - 4, ly - 4, x + 4, ly + 4), fill=ACCENT)
    if dropped:
        for x in range(a + 8, b - 8, 14):
            d.line(p(x, ly, x + 6, ly), fill=LINE, width=2 * S)
        route, colour = "connection lost", WARN
    else:
        d.line(p(a + 8, ly, b - 8, ly), fill=LINE, width=2 * S)
        route = "LAN, direct" if t < DROP[0] else "Tailscale, direct"
        colour = MUTED
    rw = d.textlength(route, font=TINY) / S
    d.text(p((a + b) / 2 - rw / 2, ly - 26), route, font=TINY, fill=colour)

    for s in START:
        k = (t - s) / FLY
        if 0 <= k < 1:
            x = a + 8 + (b - a - 26) * ease(k)
            d.rounded_rectangle(p(x, ly - 5, x + 10, ly + 5), radius=2 * S, fill=PACKET)

    # The chunk map: each chunk fills its cell when it arrives.
    cy, gap = 178, 4
    cw = (760 - x0 - gap * (CHUNKS - 1)) / CHUNKS
    for i in range(CHUNKS):
        cx = x0 + i * (cw + gap)
        on = t >= START[i] + FLY
        fill = mix(LINE, ACCENT, fade) if on else LINE
        d.rounded_rectangle(p(cx, cy, cx + cw, cy + 10), radius=2 * S, fill=fill)

    if dropped:
        status = f"{arrived}/{CHUNKS} chunks kept, resuming"
    elif t >= DONE:
        status = f"{CHUNKS}/{CHUNKS} chunks, verified, AES-256-GCM end to end"
    else:
        status = f"{arrived}/{CHUNKS} chunks, AES-256-GCM end to end"
    d.text(p(x0, 202), status, font=TINY, fill=mix(BG, MUTED, max(fade, 0.35)))

    return im.resize((W, H), Image.LANCZOS)


def main() -> None:
    with tempfile.TemporaryDirectory() as tmp:
        for n in range(FRAMES):
            frame(n / FRAMES).save(f"{tmp}/{n:04d}.png")
        graph = "split[a][b];[a]palettegen=max_colors=64:stats_mode=full[p];[b][p]paletteuse=dither=none"
        subprocess.run(
            ["ffmpeg", "-loglevel", "error", "-y", "-framerate", str(FPS),
             "-i", f"{tmp}/%04d.png", "-filter_complex", graph, "-loop", "0", str(OUT)],
            check=True,
        )
    print(OUT, OUT.stat().st_size // 1024, "KB", file=sys.stderr)


if __name__ == "__main__":
    main()
