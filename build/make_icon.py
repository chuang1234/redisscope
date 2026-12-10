"""生成 RedisScope 应用图标：红色圆角方块 + 白色 R + 底部递增数据柱。

输出：
  build/appicon.png          1024x1024 源图（Wails 用）
  build/windows/icon.ico     多尺寸 ico（exe / 窗口 / 任务栏）
  frontend/public/icon.png   512 前端侧边栏用
  build/icon-preview.png     多尺寸预览，人眼检查用
"""
from pathlib import Path

import random

from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parent.parent
S = 2048          # 超采样画布
RADIUS = 470      # 圆角，约 23%，接近 Win11 图标观感
TOP = (255, 110, 96)
BOTTOM = (176, 40, 34)


def gradient(size: int) -> Image.Image:
    """左上到右下的对角渐变。加一点抖动，避免大面积纯色渐变出现色带。"""
    base = Image.new("RGB", (size, size))
    px = base.load()
    rnd = random.Random(7)
    for y in range(size):
        for x in range(size):
            t = (x * 0.35 + y * 0.65) / size
            n = rnd.randint(-2, 2)
            px[x, y] = (
                max(0, min(255, int(TOP[0] + (BOTTOM[0] - TOP[0]) * t) + n)),
                max(0, min(255, int(TOP[1] + (BOTTOM[1] - TOP[1]) * t) + n)),
                max(0, min(255, int(TOP[2] + (BOTTOM[2] - TOP[2]) * t) + n)),
            )
    return base


def build_master(bars: bool = True) -> Image.Image:
    """bars=True 是完整版（R + 数据柱）；False 是极简版（只有 R），给 16/20/24 这类极小尺寸用。

    小尺寸像素太少，R 和柱子会挤在一起糊成一团，所以小图只留最有余力的那个字母。
    """
    tile = gradient(S)

    # 顶部一层很淡的高光，避免整块纯平（线性，不留弧线痕迹）
    hi = Image.new("L", (S, S), 0)
    hp = hi.load()
    for y in range(int(S * 0.5)):
        v = int((1 - y / (S * 0.5)) * 18)
        for x in range(S):
            hp[x, y] = v
    tile = Image.composite(Image.new("RGB", (S, S), (255, 255, 255)), tile, hi)

    # 圆角遮罩
    mask = Image.new("L", (S, S), 0)
    ImageDraw.Draw(mask).rounded_rectangle([0, 0, S - 1, S - 1], RADIUS, fill=255)

    icon = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    icon.paste(tile, (0, 0), mask)

    d = ImageDraw.Draw(icon)
    white = (255, 255, 255, 255)

    # 字母 R：Arial Black，完整版视觉居中偏上，极简版占满整块
    font = ImageFont.truetype(r"C:\Windows\Fonts\ariblk.ttf", 1000 if bars else 1300)
    cy = 760 if bars else 1024
    box = d.textbbox((0, 0), "R", font=font)
    tw, th = box[2] - box[0], box[3] - box[1]
    d.text((S / 2 - tw / 2 - box[0], cy - th / 2 - box[1]), "R", font=font, fill=white)

    if bars:
        # 底部三根递增数据柱
        bars_def = [(110, 260, 0.55), (110, 380, 0.78), (110, 500, 1.0)]
        gap = 70
        total = sum(b[0] for b in bars_def) + gap * (len(bars_def) - 1)
        x = S / 2 - total / 2
        baseline = 1720
        for w, h, alpha in bars_def:
            d.rounded_rectangle(
                [x, baseline - h, x + w, baseline],
                radius=34,
                fill=(255, 255, 255, int(255 * (0.45 + 0.55 * alpha))),
            )
            x += w + gap

    return icon


def main():
    master = build_master()
    master_small = build_master(bars=False)
    master.resize((1024, 1024), Image.LANCZOS).save(ROOT / "build" / "appicon.png")

    public = ROOT / "frontend" / "public"
    public.mkdir(parents=True, exist_ok=True)
    master.resize((512, 512), Image.LANCZOS).save(public / "icon.png")

    sizes = [16, 20, 24, 32, 40, 48, 64, 96, 128, 256]
    # 24px 及以下换成极简版，保证任务栏/标题栏/文件列表里能认出 R
    frames = [
        (master_small if s <= 24 else master).resize((s, s), Image.LANCZOS) for s in sizes
    ]
    frames[-1].save(
        ROOT / "build" / "windows" / "icon.ico",
        format="ICO",
        sizes=[(s, s) for s in sizes],
        append_images=frames[:-1],
    )

    # 预览图：几种典型尺寸并排，深/浅底各一行
    pad, gap = 18, 14
    w = sum(s for s in (16, 24, 32, 48, 64, 128)) + gap * 5 + pad * 2
    h = 128 + pad * 2
    for name, bg in (("light", (244, 246, 250)), ("dark", (18, 22, 30))):
        sheet = Image.new("RGB", (w, h), bg)
        x = pad
        for s in (16, 24, 32, 48, 64, 128):
            src = master_small if s <= 24 else master
            img = src.resize((s, s), Image.LANCZOS)
            sheet.paste(img, (x, h - pad - s), img)
            x += s + gap
        sheet.save(ROOT / "build" / f"icon-preview-{name}.png")

    print("done")


if __name__ == "__main__":
    main()