"""Derives MessengerX's emoji font and picker PNGs from Google's Noto Color Emoji.

Cascades draws text with Monotype iType, which loads a font through a FontFaceRule but
applies none of its GSUB. On BB10 the full 109 ppem font is ~10.7 MB and stalls/eats RAM.
So:
  - keep only single-codepoint glyphs >= U+0100 (digits/punctuation stay on Slate Pro)
  - map U+20E3 (keycap combining frame) to ZWJ's empty glyph so "1️⃣" won't draw "?"
  - write 54 px PNGs ONLY for the curated picker codepoints in PICKER_CODEPOINTS
  - scale every colour bitmap from 109 ppem down to 32 ppem

Usage:
    build-emoji-assets.py <NotoColorEmoji.ttf> <MessengerEmoji.ttf> <png folder>
"""
import io
import os
import sys

from fontTools import subset
from fontTools.ttLib import TTFont
from PIL import Image

CELL = 54  # picker cell PNG size (6 du on Q10)
PPEM = 32  # body text emoji size on BB10

# Curated single-codepoint emojis matching assets/EmojiPicker.qml (5 categories)
PICKER_CODEPOINTS = [
    # 1. Smileys (57)
    0x1F600, 0x1F603, 0x1F604, 0x1F601, 0x1F606, 0x1F605, 0x1F923,
    0x1F602, 0x1F642, 0x1F609, 0x1F60A, 0x1F607, 0x1F970, 0x1F60D,
    0x1F929, 0x1F618, 0x1F60B, 0x1F61C, 0x1F92A, 0x1F917, 0x1F92D,
    0x1F914, 0x1F610, 0x1F60F, 0x1F612, 0x1F644, 0x1F60C, 0x1F614,
    0x1F634, 0x1F973, 0x1F60E, 0x1F97A, 0x1F622, 0x1F62D, 0x1F621,
    0x1FAE0, 0x1FAE1, 0x1FAE2, 0x1FAE3, 0x1FAE4, 0x1FAE5, 0x1FAE8,
    0x1FAE9, 0x1F972, 0x1F978, 0x1F928, 0x1F631, 0x1F624, 0x1F92C,
    0x1F92E, 0x1F922, 0x1F975, 0x1F976, 0x1F974, 0x1F608, 0x1F47B,
    0x1F921,
    # 2. Love & Gestures (44)
    0x2764,  0x1F9E1, 0x1F49B, 0x1F49A, 0x1F499, 0x1F49C, 0x1F5A4,
    0x1F494, 0x1F495, 0x1F496, 0x1F498, 0x1F48B, 0x1FAF6, 0x1F44D,
    0x1F44E, 0x1F44C, 0x1F90C, 0x270C,  0x1F91E, 0x1F919, 0x1F44B,
    0x1F44F, 0x1F64C, 0x1F64F, 0x1F91D, 0x1F4AA, 0x1F979, 0x1F92F,
    0x1FA77, 0x1FA75, 0x1FA76, 0x1F90D, 0x1F90E, 0x1FAF0, 0x1FAF1,
    0x1FAF2, 0x1FAF5, 0x1FAF7, 0x1FAF8, 0x1F918, 0x1F91C, 0x1F91B,
    0x1F90F, 0x1F91F,
    # 3. Animals & Nature (38)
    0x1F436, 0x1F431, 0x1F42D, 0x1F430, 0x1F98A, 0x1F43B, 0x1F43C,
    0x1F428, 0x1F42F, 0x1F981, 0x1F437, 0x1F438, 0x1F435, 0x1F425,
    0x1F98B, 0x1F338, 0x1F339, 0x1F33B, 0x1F340, 0x2B50,  0x1F319,
    0x1FABC, 0x1FABD, 0x1FABB, 0x1FAB7, 0x1FABE, 0x1FABF, 0x1FACE,
    0x1FACF, 0x1FAB8, 0x1F408, 0x1F415, 0x1F99C, 0x1F422, 0x1F433,
    0x1F308, 0x2600,  0x26A1,
    # 4. Food & Drink (37)
    0x1F34E, 0x1F353, 0x1F352, 0x1F351, 0x1F349, 0x1F34A, 0x1F34B,
    0x1F355, 0x1F354, 0x1F35F, 0x1F35C, 0x1F363, 0x1F370, 0x1F382,
    0x1F36B, 0x1F36D, 0x2615,  0x1F9CB, 0x1F37A, 0x1F377, 0x1F942,
    0x1FADA, 0x1FADB, 0x1FADC, 0x1FAD8, 0x1FAD9, 0x1FAD7, 0x1F950,
    0x1F95E, 0x1F957, 0x1F32E, 0x1F35D, 0x1F366, 0x1F369, 0x1F36A,
    0x1F964, 0x1F375,
    # 5. Activities & Symbols (46)
    0x1F525, 0x2728,  0x1F389, 0x1F38A, 0x1F388, 0x1F381, 0x1F3C6,
    0x26BD,  0x1F3C0, 0x1F3AE, 0x1F3B5, 0x1F3B6, 0x1F3A4, 0x1F4F7,
    0x1F4F1, 0x1F4BB, 0x1F4A1, 0x1F4B0, 0x1F4AF, 0x2705,  0x274C,
    0x1F4A4, 0x1F4A5, 0x1F4A2, 0x1F4AC, 0x1F440, 0x1F480, 0x1F4A9,
    0x1FADF, 0x1FAA9, 0x1FA87, 0x1FA88, 0x1FA89, 0x1FAAC, 0x1F680,
    0x1F451, 0x1F48E, 0x1F3AF, 0x1F3B2, 0x1F3B8, 0x1F3AC, 0x1F514,
    0x1F4CC, 0x1F441, 0x1F916, 0x1F47D,
]

# Additional reaction emojis not in the composer picker grid
EXTRA_REACTION_CODEPOINTS = [
    0x1F62E,
]


def main(src, dst, pngs):
    font = TTFont(src)
    options = subset.Options()
    options.layout_features = []
    options.drop_tables += ["GSUB", "GPOS", "GDEF"]
    options.name_IDs = ["*"]
    sub = subset.Subsetter(options)
    sub.populate(unicodes=[u for u in font.getBestCmap() if u >= 0x100])
    sub.subset(font)

    # U+20E3 (keycap combining frame) has no GSUB in iType; map to ZWJ's empty glyph.
    for table in font["cmap"].tables:
        if 0x200D in table.cmap:
            table.cmap[0x20E3] = table.cmap[0x200D]

    os.makedirs(pngs, exist_ok=True)
    cmap = font.getBestCmap()
    glyphs = font["CBDT"].strikeData[0]
    missing = []
    written = 0
    for cp in sorted(set(PICKER_CODEPOINTS + EXTRA_REACTION_CODEPOINTS)):
        name = cmap.get(cp)
        if not name or name not in glyphs:
            missing.append(hex(cp))
            continue
        img = Image.open(io.BytesIO(glyphs[name].imageData)).convert("RGBA")
        k = min(CELL / img.width, CELL / img.height)
        img = img.resize((max(1, round(img.width * k)), max(1, round(img.height * k))), Image.LANCZOS)
        cell = Image.new("RGBA", (CELL, CELL), (0, 0, 0, 0))
        cell.paste(img, ((CELL - img.width) // 2, (CELL - img.height) // 2))
        cell.save(os.path.join(pngs, "%x.png" % cp), optimize=True)
        written += 1

    if missing:
        raise RuntimeError("Missing picker codepoints in font: %s" % ", ".join(missing))

    (strike,) = font["CBLC"].strikes
    size = strike.bitmapSizeTable
    scale = PPEM / size.ppemX
    for bitmap in font["CBDT"].strikeData[0].values():
        m = bitmap.metrics
        w, h = max(1, round(m.width * scale)), max(1, round(m.height * scale))
        out = io.BytesIO()
        Image.open(io.BytesIO(bitmap.imageData)).resize((w, h), Image.LANCZOS).save(
            out, "PNG", optimize=True
        )
        bitmap.imageData = out.getvalue()
        m.width, m.height = w, h
        m.BearingX, m.BearingY = round(m.BearingX * scale), round(m.BearingY * scale)
        m.Advance = round(m.Advance * scale)
    size.ppemX = size.ppemY = PPEM
    for lines in (size.hori, size.vert):
        for name in (
            "ascender",
            "descender",
            "widthMax",
            "minOriginSB",
            "minAdvanceSB",
            "maxBeforeBL",
            "minAfterBL",
        ):
            setattr(lines, name, round(getattr(lines, name) * scale))

    os.makedirs(os.path.dirname(dst), exist_ok=True)
    font.save(dst)
    print(
        "%s: %d glyphs, %d code points, %d ppem, %d picker PNGs"
        % (dst, len(font.getGlyphOrder()), len(font.getBestCmap()), PPEM, written)
    )


if __name__ == "__main__":
    main(*sys.argv[1:])
