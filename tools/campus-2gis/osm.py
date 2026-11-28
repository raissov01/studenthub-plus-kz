#!/usr/bin/env python3
"""One light Overpass query for the OSM cross-check of the campus data (build.py compares the two).

Overpass policy (wiki.openstreetmap.org/wiki/Overpass_API): far below 10 000 requests a day; we send ONE request
and cache the answer in cache/osm.json; it is not sent again unless --refresh.
  python3 -I tools/campus-2gis/osm.py
"""
import argparse
import json
import os
import sys
import urllib.parse
import urllib.request
from datetime import datetime, timezone

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, 'cache', 'osm.json')
URL = os.environ.get('OVERPASS_URL', 'https://overpass-api.de/api/interpreter')
UA = 'siva-campus-map/1.0 (one-off cross-check)'

# main campus bbox (south, west, north, east) and the off-campus KATU buildings (2GIS points)
BBOX = (51.1835, 71.4040, 51.1905, 71.4185)
POINTS = [(51.174143, 71.407337), (51.130045, 71.587779), (51.128399, 71.589983), (51.166583, 71.40814)]

QUERY = '[out:json][timeout:40];(' + f'way["building"]({BBOX[0]},{BBOX[1]},{BBOX[2]},{BBOX[3]});' + ''.join(
    f'way["building"](around:70,{la},{lo});' for la, lo in POINTS) + ');out tags geom;'


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--refresh', action='store_true')
    a = ap.parse_args()
    if os.path.exists(OUT) and not a.refresh:
        print(f'{OUT} exists (use --refresh)', file=sys.stderr)
        return
    body = urllib.parse.urlencode({'data': QUERY}).encode()
    req = urllib.request.Request(URL, data=body, headers={'User-Agent': UA})
    with urllib.request.urlopen(req, timeout=90) as r:
        d = json.load(r)
    d['_fetched_at'] = datetime.now(timezone.utc).replace(microsecond=0).isoformat()
    d['_query'] = QUERY
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    with open(OUT, 'w', encoding='utf-8') as f:
        json.dump(d, f, ensure_ascii=False)
    print(f'{len(d.get("elements", []))} OSM ways -> {OUT}', file=sys.stderr)


if __name__ == '__main__':
    main()
