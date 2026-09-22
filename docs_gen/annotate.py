# -*- coding: utf-8 -*-
"""Annotate the new GUI screenshots with red region boxes + numbered circles."""
from PIL import Image, ImageDraw, ImageFont

RED = (220, 20, 20)
BOX_W = 3

# Region boxes on the 786x673 screenshot (x1,y1,x2,y2), matching the new 6-button
# layout + language toggle. Coordinates tuned against gui.go (window 800x680).
# Screenshot is client area scaled ~0.9825; we annotate 6 logical areas:
#  1 local GPU status, 2 match result, 3 options, 4 log/progress, 5 action buttons,
#  6 language toggle (top-right).
REGIONS = [
    (8,   40, 770, 152),   # 1 local GPU & driver status
    (8,  160, 770, 268),   # 2 NVIDIA official match
    (8,  276, 770, 344),   # 3 deployment & stability options
    (8,  352, 770, 588),   # 4 progress + log
    (8,  596, 770, 664),   # 5 action buttons
    (688, 42, 778,  64),   # 6 language toggle (inside area 1, top-right)
]
# Number badge centers (left of each region, on the box edge)
BADGES = [
    (14,  96),   # 1
    (14, 214),   # 2
    (14, 310),   # 3
    (14, 470),   # 4
    (14, 630),   # 5
    (733, 80),   # 6 (below the toggle button, in the empty gap before area 2)
]
RADIUS = 16


def font(size):
    for name in ("arialbd.ttf", "arial.ttf", "segoeuib.ttf", "msyhbd.ttc"):
        try:
            return ImageFont.truetype(name, size)
        except OSError:
            continue
    return ImageFont.load_default()


def annotate(src, dst):
    im = Image.open(src).convert("RGB")
    d = ImageDraw.Draw(im)
    # boxes
    for (x1, y1, x2, y2) in REGIONS:
        d.rectangle([x1, y1, x2, y2], outline=RED, width=BOX_W)
    # badges
    f = font(26)
    for i, (cx, cy) in enumerate(BADGES, start=1):
        d.ellipse([cx - RADIUS, cy - RADIUS, cx + RADIUS, cy + RADIUS],
                  fill=RED, outline=(255, 255, 255), width=2)
        t = str(i)
        bb = d.textbbox((0, 0), t, font=f)
        w, h = bb[2] - bb[0], bb[3] - bb[1]
        d.text((cx - w / 2 - bb[0], cy - h / 2 - bb[1]), t, fill=(255, 255, 255), font=f)
    im.save(dst)
    print("saved", dst)


if __name__ == "__main__":
    annotate(r"D:\NvidiaDriverTool\ZOjwng4L7l.png", r"D:\NvidiaDriverTool\docs_gen\zh_annotated.png")
    annotate(r"D:\NvidiaDriverTool\vB1xFpOEiI.png", r"D:\NvidiaDriverTool\docs_gen\en_annotated.png")
