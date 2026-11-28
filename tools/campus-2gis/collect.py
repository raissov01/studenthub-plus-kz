#!/usr/bin/env python3
"""KATU campus data from 2gis.kz pages (run on the laptop, by hand; docs/CAMPUS_MAP.md).

The owner holds written permission from 2GIS's director to use 2GIS data. We still collect politely:
  * one page at a time, >= 3 s apart (DELAY), a normal browser User-Agent with nothing personal in it;
  * every page is cached under cache/ (git-ignored) and never fetched again unless --refresh;
  * no captcha bypass: a page without the embedded state (captcha, block, error) stops the run (exit 2).

What we keep (facts only): ids, names, address, address comment («5 корпус»), floors, point, building polygon,
entrances, rubrics (categories) and opening hours. No photos, reviews, ratings, contacts or 2GIS branding.

  python3 -I tools/campus-2gis/collect.py            # fetch what is missing in cache/, then build
  python3 -I tools/campus-2gis/collect.py --offline  # build from cache/ only
Output: raw.json (all items, one per 2GIS id) next to this file; build.py turns it into the app's data file.
"""
import argparse
import json
import os
import re
import sys
import time
import urllib.parse
import urllib.request
from datetime import datetime, timezone

HERE = os.path.dirname(os.path.abspath(__file__))
CACHE = os.path.join(HERE, 'cache')
RAW = os.path.join(HERE, 'raw.json')
DELAY = 4.0  # seconds between two requests (>= 3 s asked)
UA = ('Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) '
      'Chrome/142.0.0.0 Safari/537.36')

# main campus centre (Жеңіс даңғылы, 62) and the "nearby" radius for POIs found by search
CAMPUS = (51.18692, 71.41178)
NEAR_M = 450

ORG = '70000001018097288'  # «Казахский агротехнический исследовательский университет им. С. Сейфуллина»


def page_urls():
    """(key, url, purpose) of every page we read. Paged lists stop when a page has no new items."""
    q = urllib.parse.quote
    m = f'?m={CAMPUS[1]}%2C{CAMPUS[0]}%2F17'
    out = []
    for p in (1, 2):
        out.append((f'branches-{p}', f'https://2gis.kz/astana/branches/{ORG}' + (f'/page/{p}' if p > 1 else ''), 'building'))
    for p in (1, 2, 3):
        s = f'/page/{p}' if p > 1 else ''
        out.append((f'search-katu-{p}', f'https://2gis.kz/astana/search/{q("Казахский агротехнический")}{s}', 'building'))
    for p in (1, 2):
        s = f'/page/{p}' if p > 1 else ''
        out.append((f'search-dorm-{p}', f'https://2gis.kz/astana/search/{q("общежитие КазАТУ")}{s}', 'building'))
    # POIs around the campus: the map viewport (m=) ranks nearby results first; only items within NEAR_M are kept
    for key, query in (('canteen', 'столовая'), ('cafe', 'кафе'), ('library', 'библиотека'), ('medical', 'медпункт'),
                       ('atm', 'банкомат'), ('print', 'копировальные услуги'), ('shop', 'продуктовый магазин'),
                       ('gym', 'спортзал'), ('pharmacy', 'аптека')):
        out.append((f'poi-{key}', f'https://2gis.kz/astana/search/{q(query)}{m}', 'poi:' + key))
    # PE classes: «Спорт зал Потанина 16/1» (the «Сарыарқа» sports complex), kept whatever the distance
    out.append(('pe-potanin', f'https://2gis.kz/astana/search/{q("Сарыарка спортивный комплекс Потанина 16/1", safe="")}', 'pe'))
    return out


class Blocked(Exception):
    pass


def fetch(key, url, refresh=False, offline=False):
    path = os.path.join(CACHE, key + '.html')
    meta = os.path.join(CACHE, key + '.meta.json')
    if os.path.exists(path) and not refresh:
        with open(path, encoding='utf-8') as f:
            html = f.read()
        with open(meta, encoding='utf-8') as f:
            return html, json.load(f)['fetched_at']
    if offline:
        return None, None
    req = urllib.request.Request(url, headers={'User-Agent': UA, 'Accept-Language': 'ru-RU,ru;q=0.9,kk;q=0.8',
                                               'Accept': 'text/html,application/xhtml+xml'})
    print(f'GET {url}', file=sys.stderr)
    with urllib.request.urlopen(req, timeout=30) as r:
        html = r.read().decode('utf-8', 'replace')
    if 'var initialState = JSON.parse(' not in html:
        os.makedirs(CACHE, exist_ok=True)
        with open(os.path.join(CACHE, key + '.rejected.html'), 'w', encoding='utf-8') as f:
            f.write(html)  # kept for a look by hand; never parsed
        raise Blocked(f'{url}: no embedded state (captcha or block?) — stopping, nothing more is requested')
    os.makedirs(CACHE, exist_ok=True)
    fetched = datetime.now(timezone.utc).replace(microsecond=0).isoformat()
    with open(path, 'w', encoding='utf-8') as f:
        f.write(html)
    with open(meta, 'w', encoding='utf-8') as f:
        json.dump({'url': url, 'fetched_at': fetched}, f)
    time.sleep(DELAY)
    return html, fetched


def state_of(html):
    """the page's embedded `var initialState = JSON.parse('…')` as a dict"""
    start = html.index("var initialState = JSON.parse('") + len("var initialState = JSON.parse('")
    end = html.index("')", start)
    raw = html[start:end]
    txt = raw.encode('utf-8').decode('unicode_escape').encode('latin-1').decode('utf-8')
    return json.loads(txt)


def metres(a, b):
    import math
    r = math.pi / 180
    dlat, dlon = (b[0] - a[0]) * r, (b[1] - a[1]) * r
    h = math.sin(dlat / 2) ** 2 + math.cos(a[0] * r) * math.cos(b[0] * r) * math.sin(dlon / 2) ** 2
    return 2 * 6371000 * math.asin(math.sqrt(h))


def fact(item):
    """the facts we keep from one 2GIS profile"""
    geo = (item.get('geometry') or {})
    hover = None
    for g in item.get('group') or []:
        h = (g.get('geometry') or {}).get('hover')
        if h and h.startswith(('POLYGON', 'MULTIPOLYGON')):
            hover = h
            break
    if not hover and (geo.get('hover') or '').startswith(('POLYGON', 'MULTIPOLYGON')):
        hover = geo['hover']
    links = item.get('links') or {}
    entrances = []
    for e in links.get('entrances') or []:
        pts = (e.get('geometry') or {}).get('points') or []
        vec = (e.get('geometry') or {}).get('vectors') or []
        if pts:
            entrances.append({'id': e.get('id'), 'point': pts[0], 'vector': vec[0] if vec else None,
                              'primary': bool(e.get('is_primary'))})
    addr = item.get('address') or {}
    sched = item.get('schedule') or None
    if sched:
        sched = {k: v for k, v in sched.items() if k in ('Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun', 'is_24x7', 'comment')}
    name_ex = item.get('name_ex') or {}
    return {
        'id': item.get('id'),
        'type': item.get('type'),
        'name': item.get('name'),
        'name_primary': name_ex.get('primary'),
        'name_extension': name_ex.get('extension'),
        'org_id': (item.get('org') or {}).get('id'),
        'building_id': addr.get('building_id'),
        'building_name': addr.get('building_name') or item.get('building_name'),
        'address': item.get('address_name'),
        'address_comment': item.get('address_comment'),
        'floors': (item.get('floors') or {}).get('ground_count'),
        'point': item.get('point'),
        'polygon': hover,
        'entrances': entrances,
        'rubrics': [r.get('name') for r in item.get('rubrics') or []],
        'purpose': item.get('purpose_name'),
        'schedule': sched,
        'updated_at': (item.get('dates') or {}).get('updated_at'),
    }


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--offline', action='store_true', help='use cache/ only')
    ap.add_argument('--refresh', action='store_true', help='fetch every page again')
    args = ap.parse_args()
    items, pages = {}, []
    for key, url, purpose in page_urls():
        try:
            html, fetched = fetch(key, url, refresh=args.refresh, offline=args.offline)
        except Blocked as e:
            print(e, file=sys.stderr)
            sys.exit(2)
        except Exception as e:  # network error, 404 of a page past the end: note and go on
            print(f'skip {url}: {e}', file=sys.stderr)
            pages.append({'key': key, 'url': url, 'purpose': purpose, 'error': str(e)})
            continue
        if html is None:
            continue
        st = state_of(html)
        prof = ((st.get('data') or {}).get('entity') or {}).get('profile') or {}
        new = 0
        for pid, p in prof.items():
            d = p.get('data') or {}
            if not d.get('id'):
                continue
            f = fact(d)
            if purpose == 'pe' and 'Потанина, 16/1' not in (f['address'] or ''):
                continue
            if purpose.startswith('poi:'):
                pt = f['point']
                if not pt or metres(CAMPUS, (pt['lat'], pt['lon'])) > NEAR_M:
                    continue
            f.setdefault('found_by', [])
            prev = items.get(f['id'])
            if prev:
                prev['found_by'] = sorted(set(prev['found_by'] + [purpose]))
                continue
            f['found_by'] = [purpose]
            f['source_url'] = url
            f['fetched_at'] = fetched
            items[f['id']] = f
            new += 1
        pages.append({'key': key, 'url': url, 'purpose': purpose, 'fetched_at': fetched, 'profiles': len(prof), 'kept': new})
        print(f'{key}: {len(prof)} profiles, {new} new', file=sys.stderr)
    with open(RAW, 'w', encoding='utf-8') as f:
        json.dump({'pages': pages, 'items': sorted(items.values(), key=lambda x: x['id'])}, f, ensure_ascii=False, indent=1)
    print(f'{len(items)} items -> {RAW}', file=sys.stderr)


if __name__ == '__main__':
    main()
