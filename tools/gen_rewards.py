#!/usr/bin/env python3
"""Generate an OpenPak Rewards import JSON for Super Animal Royale (Switch) cosmetics,
and optionally extract 320x320 transparent RGBA PNG preview art from the local Switch
data.unity3d bundle.

Reads the user's own extracted data.unity3d from a Switch dump (e.g. v1703936).
Parses the plaintext cosmetic JSON TextAssets (_hats, _clothes, _glasses, _beards,
_neck, _umbrellas, _gravestones, _deathExplosions, _emotes, _pets) and resolves
English display names from _languages (Item.<inventoryID>).

Usage:
    python3 tools/gen_rewards.py \
        --data data.unity3d \
        --rev switch-v1703936 \
        --out super-animal-royale-rewards-import.json \
        [--out-art /path/to/art --contact-sheet sheet.png]
"""

import argparse
import hashlib
import json
import os
import re
import sys

import UnityPy

GAME_ID = "super-animal-royale"

# (TextAsset name, Rewards slot, default price in Rewards points / S.A.W. Tickets)
TABLES = [
    ("_hats", "hat", 100),
    ("_clothes", "clothes", 150),
    ("_glasses", "glasses", 80),
    ("_beards", "beard", 60),
    ("_neck", "neck", 60),
    ("_umbrellas", "umbrella", 120),
    ("_gravestones", "gravestone", 100),
    ("_deathExplosions", "death_explosion", 150),
    ("_emotes", "emote", 120),
    ("_pets", "pet", 200),
]

SLUG_RE = re.compile(r"[^a-z0-9]+")


def game_item_id(game: str, slot: str, ref: str) -> str:
    slug = SLUG_RE.sub("-", ref.lower()).strip("-")
    iid = f"{game}-{slot}-{slug}"
    if len(iid) > 63 or not slug:
        h = hashlib.sha1(f"{game}\x00{slot}\x00{ref}".encode()).hexdigest()[:8]
        iid = iid[:54].rstrip("-") + "-" + h
    return iid


def humanize(ref: str) -> str:
    s = re.sub(
        r"^(Hat|Clothes|Glasses|Beard|Neck|Umbrella|Gravestone|DeathExplosion|Emote|Pet)",
        "",
        ref,
    )
    s = re.sub(r"([a-z0-9])([A-Z])", r"\1 \2", s)
    s = re.sub(r"[_\-]+", " ", s).strip()
    return (s or ref)[:80]


def square_png(img, size: int = 320, pad: int = 16):
    from PIL import Image

    img = img.convert("RGBA")
    bbox = img.getbbox()
    if bbox:
        img = img.crop(bbox)
    max_dim = size - 2 * pad
    img.thumbnail((max_dim, max_dim), Image.LANCZOS)
    canvas = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    canvas.paste(img, ((size - img.width) // 2, (size - img.height) // 2), img)
    return canvas


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--data", required=True, help="Path to extracted SAR data.unity3d")
    ap.add_argument("--rev", default="switch-v1703936", help="catalog_rev value")
    ap.add_argument("--slots", default="all", help="Comma-separated slots or 'all'")
    ap.add_argument("--limit", type=int, default=0, help="Max items per slot (0 = unlimited)")
    ap.add_argument("--out", required=True, help="Output Rewards import JSON path")
    ap.add_argument("--out-art", help="Optional output directory for 320x320 PNG previews and manifest.json")
    ap.add_argument("--contact-sheet", help="Optional output path for a contact-sheet PNG")
    args = ap.parse_args()

    all_slots = {slot for _, slot, _ in TABLES}
    if args.slots.strip().lower() == "all":
        want_slots = all_slots
    else:
        want_slots = {s.strip().lower() for s in args.slots.split(",") if s.strip()}
        bad = want_slots - all_slots
        if bad:
            ap.error(f"unknown slots: {', '.join(sorted(bad))}")

    wanted_assets = {ta for ta, slot, _ in TABLES if slot in want_slots}
    wanted_assets.add("_languages")

    env = UnityPy.load(args.data)
    text_assets = {}
    sprite_objs = {}
    for obj in env.objects:
        if obj.type.name == "TextAsset":
            d = obj.read()
            if d.m_Name in wanted_assets:
                text_assets[d.m_Name] = d.m_Script
        elif args.out_art and obj.type.name == "Sprite":
            d = obj.read()
            sprite_objs.setdefault(d.m_Name.lower(), obj)

    lang = json.loads(text_assets.get("_languages", "{}"))

    items = []
    icon_by_ref = {}
    seen = set()
    counts = {}

    for ta_name, slot, price in TABLES:
        if slot not in want_slots or ta_name not in text_assets:
            continue
        arr = json.loads(text_assets[ta_name])
        slot_items = []
        for entry in arr:
            ref = (entry.get("inventoryID") or "").strip()
            if not ref or "**Null**" in ref or len(ref) > 120 or ref in seen:
                continue
            seen.add(ref)
            icon_key = (entry.get("icon") or "").split("/")[-1].strip().lower()
            loc = lang.get(f"Item.{ref}") or {}
            name = (loc.get("english") or "").strip() or humanize(ref)
            name = name[:80]
            slot_items.append({
                "slot": slot,
                "game_ref": ref,
                "name": name,
                "origin": "store",
                "rarity": "common",
                "platforms": ["switch"],
                "deliverable": True,
                "price": price,
            })
            icon_by_ref[ref] = icon_key
        slot_items.sort(key=lambda x: x["game_ref"])
        if args.limit > 0:
            slot_items = slot_items[: args.limit]
        counts[slot] = len(slot_items)
        items.extend(slot_items)

    os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump({"catalog_rev": args.rev, "items": items}, f, indent=2)
        f.write("\n")
    print(f"wrote {len(items)} items to {args.out}: {counts}")

    if args.out_art:
        from PIL import Image

        os.makedirs(args.out_art, exist_ok=True)
        manifest = {}
        tiles = []
        missing = 0
        for it in items:
            ref = it["game_ref"]
            icon_key = icon_by_ref.get(ref, "")
            sobj = sprite_objs.get(icon_key) if icon_key else None
            if sobj is None:
                missing += 1
                continue
            sd = sobj.read()
            iid = game_item_id(GAME_ID, it["slot"], ref)
            sq = square_png(sd.image)
            out_png = os.path.join(args.out_art, f"{iid}.png")
            sq.save(out_png, optimize=True)
            if len(tiles) < 256:
                tiles.append(sq)
            manifest[iid] = {
                "game_ref": ref,
                "slot": it["slot"],
                "name": it["name"],
                "origin": it["origin"],
                "price": it["price"],
                "sprite": sd.m_Name,
                "png": out_png,
            }
        with open(os.path.join(args.out_art, "manifest.json"), "w", encoding="utf-8") as f:
            json.dump(manifest, f, indent=2)
            f.write("\n")
        print(f"extracted {len(manifest)}/{len(items)} preview PNGs to {args.out_art} (missing={missing})")

        if args.contact_sheet and tiles:
            cols = 16
            rows_n = (len(tiles) + cols - 1) // cols
            cell = 96
            sheet = Image.new("RGBA", (cols * cell, rows_n * cell), (32, 36, 44, 255))
            for idx, im in enumerate(tiles):
                thumb = im.resize((cell - 8, cell - 8), Image.LANCZOS)
                r, c = divmod(idx, cols)
                sheet.paste(thumb, (c * cell + 4, r * cell + 4), thumb)
            os.makedirs(os.path.dirname(os.path.abspath(args.contact_sheet)), exist_ok=True)
            sheet.save(args.contact_sheet)
            print(f"wrote contact sheet (first {len(tiles)} items) to {args.contact_sheet}")

    return 0


if __name__ == "__main__":
    sys.exit(main())
