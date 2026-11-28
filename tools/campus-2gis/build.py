#!/usr/bin/env python3
"""raw.json (collect.py) + OSM (osm.py, or the research run's Overpass answer) + the names table below
-> frontend/src/lib/data/campus-map.json (what the app ships) and campus-map.provenance.json (where every fact is from).

  python3 -I tools/campus-2gis/build.py
Names: what students call a building (primary), aliases they type (old faculty names from 2GIS, «5 корпус», «техфак»),
the institutes inside (keys of katu-structure.json; the mapping old faculty -> institute is OUR inference, flagged
`institutesConfirmed: false`) and the number + address. Ids b1..b15 are the app's old building ids (events, clubs,
lost & found point at them) and must not change.
"""
import json
import math
import os
import re
import sys
from datetime import datetime, timezone

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, '..', '..'))
DATA = os.path.join(ROOT, 'frontend', 'src', 'lib', 'data')
OUT = os.path.join(DATA, 'campus-map.json')
PROV = os.path.join(DATA, 'campus-map.provenance.json')

KATU_ORGS = {'70000001018097288', '70000001098548164', '70000001098548578'}  # university, its dormitories, ЦОО

# our id -> facts we write by hand. gis = 2GIS building id; osm = OSM way (cross-check, and geometry when 2GIS has none)
BUILDINGS = [
    dict(id='b1', kind='study', corp=1, gis='9570784863337153', osm=1087197699,
         name={'kk': 'Бас корпус', 'ru': 'Главный корпус'}, address={'kk': 'Жеңіс даңғылы, 62', 'ru': 'проспект Женис, 62'},
         institutes=['business', 'energy'],
         aliases=['1 корпус', '1-корпус', 'главный', 'бас', 'экономфак', 'энергофак', 'Экономика факультеті', 'Экономический факультет',
                  'Энергетика факультеті', 'Энергетический факультет', 'кадр бөлімі', 'отдел кадров', 'Жеңіс 62', 'Женис 62', 'Победы 62']),
    dict(id='b2', kind='study', corp=2, gis='9570784863337263', osm=30014352,
         name={'kk': 'Биология корпусы', 'ru': 'Биологический корпус'},
         address={'kk': 'Ыбырай Алтынсарин көшесі, 2', 'ru': 'улица Ыбырая Алтынсарина, 2'},
         institutes=['vet', 'humanities', 'business'],
         aliases=['2 корпус', '2-корпус', 'биокорпус', 'ветфак', 'Ветеринария факультеті', 'Факультет ветеринарии', 'Гуманитарлық факультет',
                  'Гуманитарный факультет', 'ФКС', 'компьютерлік жүйелер', 'компьютерные системы', 'биотехнология', 'НИИ биотехнологии', 'Алтынсарин 2']),
    dict(id='b3', kind='study', corp=None, gis='9570784863337401', osm=313688540,
         name={'kk': 'Техфак, ескі корпус', 'ru': 'Техфак, старый корпус'}, address={'kk': 'Жеңіс даңғылы, 62В', 'ru': 'проспект Женис, 62в'},
         institutes=['eng'],
         aliases=['техфак', 'ескі техфак', 'старый техфак', 'Техникалық факультет', 'Технический факультет', '62В', 'Жеңіс 62В', 'Женис 62в']),
    dict(id='b4', kind='study', corp=None, gis='9570784863337307', osm=318843397,
         name={'kk': 'Әскери кафедра', 'ru': 'Военная кафедра'}, address={'kk': 'Жеңіс даңғылы, 62А', 'ru': 'проспект Женис, 62а'},
         institutes=['agro'],
         aliases=['военка', 'әскери', 'военная', 'өсімдіктерді қорғау', 'защиты и карантина растений', '62А', 'Жеңіс 62А', 'Женис 62а']),
    dict(id='b5', kind='study', corp=4, gis='9570784863345408', osm=313425961,
         name={'kk': 'Техфак, жаңа корпус', 'ru': 'Техфак, новый корпус'}, address={'kk': 'Жеңіс даңғылы, 62Б', 'ru': 'проспект Женис, 62Б'},
         institutes=['eng'],
         aliases=['4 корпус', '4-корпус', 'техфак', 'жаңа техфак', 'новый техфак', 'Техникалық факультет', 'Технический факультет', 'инжиниринг',
                  '62Б', 'Жеңіс 62Б', 'Женис 62Б']),
    dict(id='b6', kind='study', corp=None, gis='9570784863338923', osm=313689004,
         name={'kk': 'Әкімшілік ғимарат (62/1)', 'ru': 'Административное здание (62/1)'}, address={'kk': 'Жеңіс даңғылы, 62/1', 'ru': 'проспект Женис, 62/1'},
         institutes=[], aliases=['техникалық механика', 'техническая механика', '62/1']),
    dict(id='b7', kind='study', corp=5, gis='9570784863337001', osm=30014361,
         name={'kk': 'Агрономия корпусы', 'ru': 'Агрономический корпус'}, address={'kk': 'Әлия Молдағұлова көшесі, 27', 'ru': 'улица Алии Молдагуловой, 27'},
         institutes=['agro'],
         aliases=['5 корпус', '5-корпус', 'агроном', 'агрофак', 'Агрономия факультеті', 'Агрономический факультет', 'Молдағұлова 27', 'Молдагуловой 27']),
    dict(id='b8', kind='study', corp=6, gis='9570784863336375', osm=30014337,
         name={'kk': 'Сәулет корпусы', 'ru': 'Корпус архитектуры'}, address={'kk': 'Бейбітшілік көшесі, 73', 'ru': 'улица Бейбитшилик, 73'},
         institutes=['land'],
         aliases=['6 корпус', '6-корпус', 'сәулет', 'архитектура', 'землеустройство', 'жер ресурстары', 'земельные ресурсы', 'дизайн',
                  'Бейбітшілік 73', 'Бейбитшилик 73']),
    dict(id='b9', kind='dorm', corp=None, gis='9570784863345497', osm=30014342,
         name={'kk': '№4 жатақхана', 'ru': 'Общежитие №4'}, address={'kk': 'Әлия Молдағұлова көшесі, 29Г', 'ru': 'улица Алии Молдагуловой, 29г'},
         institutes=[], aliases=['4 жатақхана', 'общага 4', 'общежитие 4']),
    dict(id='b10', kind='dorm', corp=None, gis='9570784863345495', osm=30014339,
         name={'kk': '№5 жатақхана', 'ru': 'Общежитие №5'}, address={'kk': 'Әлия Молдағұлова көшесі, 29В', 'ru': 'улица Алии Молдагуловой, 29в'},
         institutes=[], aliases=['5 жатақхана', 'общага 5', 'общежитие 5', 'асхана', 'столовая']),
    dict(id='b11', kind='dorm', corp=None, gis='9570784863345483', osm=313689494,
         name={'kk': '№2А жатақхана', 'ru': 'Общежитие №2А'}, address={'kk': 'Әлия Молдағұлова көшесі, 29А', 'ru': 'улица Алии Молдагуловой, 29а'},
         institutes=[], aliases=['2А жатақхана', 'общага 2А', 'общежитие 2А']),
    dict(id='b12', kind='dorm', corp=None, gis='9570784863345458', osm=30014388,
         name={'kk': '№7 жатақхана', 'ru': 'Общежитие №7'}, address={'kk': 'Әлия Молдағұлова көшесі, 29', 'ru': 'улица Алии Молдагуловой, 29'},
         institutes=[], aliases=['7 жатақхана', 'общага 7', 'общежитие 7']),
    dict(id='b13', kind='dorm', corp=None, gis='9570784863345519', osm=313689650,
         name={'kk': '№2Б жатақхана', 'ru': 'Общежитие №2Б'}, address={'kk': 'Әлия Молдағұлова көшесі, 29Б', 'ru': 'улица Алии Молдагуловой, 29Б'},
         institutes=[], aliases=['2Б жатақхана', 'общага 2Б', 'общежитие 2Б']),
    dict(id='b14', kind='other', corp=None, gis=None, osm=30014327,
         name={'kk': '«Жастар» студенттер клубы', 'ru': 'Студенческий клуб «Жастар»'}, address={'kk': 'Әлия Молдағұлова көшесі, 27Г', 'ru': 'улица Алии Молдагуловой, 27Г'},
         institutes=[], aliases=['Жастар', 'клуб', 'актовый зал', 'концерт']),
    dict(id='b15', kind='other', corp=None, gis=None, osm=313689961,
         name={'kk': 'Қойма мен гараж', 'ru': 'Склад и гараж'}, address=None,
         institutes=[], aliases=['қойма', 'склад', 'гараж', 'ҚазАТУ қоймасы', 'Склад КазАТУ']),
    dict(id='c6', kind='dorm', corp=None, gis='9570784863345531', osm=None,
         name={'kk': '№8 жатақхана', 'ru': 'Общежитие №8'}, address={'kk': 'Әлия Молдағұлова көшесі, 27Д', 'ru': 'улица Алии Молдагуловой, 27д'},
         institutes=[], aliases=['8 жатақхана', 'общага 8', 'общежитие 8', 'ЦОО', 'СҚКО', 'студенттерге қызмет көрсету орталығы',
                                  'центр обслуживания обучающихся', 'біліктілікті арттыру', 'повышение квалификации', 'дистанционное обучение', '29Д']),
    dict(id='c2', kind='study', corp=None, gis='9570784863361069', osm=None,
         name={'kk': 'Ветеринария корпусы (Учхоз, 2Д)', 'ru': 'Ветеринарный корпус (Учхоз, 2Д)'},
         address={'kk': 'Интернациональный кенті, Армандастар көшесі, 2Д', 'ru': 'пос. Интернациональный, улица Армандастар, 2д'},
         institutes=['vet'], aliases=['учхоз', 'Армандастар', 'мал шаруашылығы', 'животноводство']),
    dict(id='c3', kind='dorm', corp=None, gis='9570784863360608', osm=None,
         name={'kk': '№6 жатақхана', 'ru': 'Общежитие №6'}, address={'kk': 'Интернациональный кенті, Армандастар көшесі, 2/2', 'ru': 'пос. Интернациональный, улица Армандастар, 2/2'},
         institutes=[], aliases=['6 жатақхана', 'общага 6', 'общежитие 6', 'Армандастар 2/2']),
    dict(id='c4', kind='dorm', corp=None, gis='9570784863343614', osm=None,
         name={'kk': '№1А жатақхана', 'ru': 'Общежитие №1А'}, address={'kk': 'Сарыарқа даңғылы, 38', 'ru': 'проспект Сарыарка, 38'},
         institutes=[], aliases=['1А жатақхана', 'общага 1А', 'общежитие 1А', 'Сарыарка 38']),
]

# search purpose -> our POI category (icons: lib/icons)
# corp numbers tied to a building by 2GIS address comments («1 корпус», «2 корпус», «5 корпус», «6 корпус»); 4 = 62Б
# comes from the app's old data only, not confirmed
CORP_CONFIRMED = {1, 2, 5, 6}

# places with our own names (owner's decision): the «Сарыарқа» sports complex where PE classes are held
POI_NAMES = {
    '70000001031505032': {'ru': 'Спорткомплекс «Сарыарка» — занятия по физкультуре', 'kk': 'Сарыарқа спорт кешені — дене шынықтыру сабақтары',
                          'aliases': ['Спорт зал Потанина 16/1', 'Потанина 16/1', 'Потанин 16/1', 'дене шынықтыру', 'физкультура', 'Сарыарка']},
}

POI_CAT = {'pe': 'gym', 'poi:canteen': 'canteen', 'poi:cafe': 'canteen', 'poi:library': 'library', 'poi:medical': 'medical', 'poi:atm': 'atm',
           'poi:print': 'print', 'poi:shop': 'shop', 'poi:gym': 'gym', 'poi:pharmacy': 'pharmacy'}
DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']


def parse_ring(wkt):
    """the outer ring of a WKT POLYGON / the first polygon of a MULTIPOLYGON as [[lon, lat], …]"""
    m = re.search(r'\(\(+([^()]+)\)', wkt)
    pts = []
    for pair in m.group(1).split(','):
        lon, lat = pair.split()
        p = [round(float(lon), 6), round(float(lat), 6)]
        if not pts or pts[-1] != p:
            pts.append(p)
    if pts[0] != pts[-1]:
        pts.append(pts[0])
    return pts


def ring_centroid(ring):
    a = cx = cy = 0.0
    for (x0, y0), (x1, y1) in zip(ring, ring[1:]):
        c = x0 * y1 - x1 * y0
        a += c
        cx += (x0 + x1) * c
        cy += (y0 + y1) * c
    if abs(a) < 1e-15:
        return ring[0]
    return [round(cx / (3 * a), 6), round(cy / (3 * a), 6)]


def point_in(ring, p):
    x, y, inside = p[0], p[1], False
    for (x0, y0), (x1, y1) in zip(ring, ring[1:]):
        if (y0 > y) != (y1 > y) and x < (x1 - x0) * (y - y0) / (y1 - y0) + x0:
            inside = not inside
    return inside


def metres(a, b):
    r = math.pi / 180
    dlat, dlon = (b[1] - a[1]) * r, (b[0] - a[0]) * r
    h = math.sin(dlat / 2) ** 2 + math.cos(a[1] * r) * math.cos(b[1] * r) * math.sin(dlon / 2) ** 2
    return 2 * 6371000 * math.asin(math.sqrt(h))


def hours(s):
    if not s:
        return None
    if s.get('is_24x7'):
        return '24/7'
    out = {}
    for d in DAYS:
        wh = (s.get(d) or {}).get('working_hours') or []
        if wh:
            out[d] = [[w['from'], w['to']] for w in wh]
    return out or None


def pt(p):
    return [round(p['lon'], 6), round(p['lat'], 6)]


def entrance(e):
    m = re.match(r'POINT\(([-\d.]+) ([-\d.]+)\)', e['point'])
    out = {'at': [round(float(m.group(1)), 6), round(float(m.group(2)), 6)]}
    if e.get('vector'):
        v = re.findall(r'([-\d.]+) ([-\d.]+)', e['vector'])
        if len(v) >= 2:  # 2GIS vector: from outside to the door; we keep where it comes from (arrow direction)
            out['from'] = [round(float(v[0][0]), 6), round(float(v[0][1]), 6)]
    return out


def load_osm():
    """{way id: {'tags', 'center' [lon, lat], 'ring' or None}} from osm.json (geometry) or the research answer (centres)"""
    out, src = {}, None
    for name in ('osm.json', 'osm-research.json'):
        path = os.path.join(HERE, 'cache', name)
        if not os.path.exists(path):
            continue
        with open(path, encoding='utf-8') as f:
            d = json.load(f)
        src = {'file': name, 'osm_base': (d.get('osm3s') or {}).get('timestamp_osm_base'), 'fetched_at': d.get('_fetched_at')}
        for e in d.get('elements', []):
            if e.get('type') != 'way':
                continue
            ring = [[round(g['lon'], 6), round(g['lat'], 6)] for g in e['geometry']] if e.get('geometry') else None
            c = e.get('center')
            center = [round(c['lon'], 6), round(c['lat'], 6)] if c else (ring_centroid(ring) if ring else None)
            out[e['id']] = {'tags': e.get('tags', {}), 'center': center, 'ring': ring}
        break
    return out, src


def norm_house(s):
    return (s or '').lower().replace(' ', '')


def main():
    with open(os.path.join(HERE, 'raw.json'), encoding='utf-8') as f:
        raw = json.load(f)
    items = raw['items']
    osm, osm_src = load_osm()
    by_bld = {}
    for it in items:
        if it.get('building_id'):
            by_bld.setdefault(it['building_id'], []).append(it)
    katu = lambda it: it.get('org_id') in KATU_ORGS or 'Сейфуллин' in (it.get('name') or '')

    buildings, prov_b, mismatches, used = [], [], [], set()
    for b in BUILDINGS:
        rows = [it for it in by_bld.get(b['gis'], []) if katu(it) or it['id'] == b['gis'] or 'building' in it['found_by']] if b['gis'] else []
        poly_row = next((it for it in rows if it.get('polygon')), None)
        ring, geo_src = None, None
        if poly_row:
            ring, geo_src = parse_ring(poly_row['polygon']), '2gis'
        elif b['osm'] and osm.get(b['osm'], {}).get('ring'):
            ring, geo_src = osm[b['osm']]['ring'], 'osm'
        if ring:
            centroid = ring_centroid(ring)
        elif rows and rows[0].get('point'):
            centroid, geo_src = pt(rows[0]['point']), '2gis'
        elif b['osm'] and osm.get(b['osm'], {}).get('center'):
            centroid, geo_src = osm[b['osm']]['center'], 'osm'
        else:
            sys.exit(f'{b["id"]}: no geometry at all')
        floors = next((it['floors'] for it in rows if it.get('floors')), None)
        ent = []
        for it in rows:
            for e in it.get('entrances') or []:
                x = entrance(e)
                if x['at'] not in [y['at'] for y in ent]:
                    ent.append(x)
        offices = []
        for it in rows:
            used.add(it['id'])
            if it.get('name_extension') or it.get('address_comment'):
                offices.append({'ru': it.get('name_extension') or '', 'where': it.get('address_comment') or '', 'gis': it['id']})
        out = {
            'id': b['id'], 'kind': b['kind'], 'name': b['name'], 'aliases': b['aliases'], 'institutes': b['institutes'],
            'institutesConfirmed': False, 'corp': b['corp'], 'address': b['address'], 'floors': floors,
            'corpConfirmed': bool(b['corp']) and b['corp'] in CORP_CONFIRMED,
            'centroid': centroid, 'polygon': ring, 'entrances': ent,
            'offices': sorted(offices, key=lambda o: o['gis']),
            # geometry = where the outline is from (null without one); point = where the centroid is from
            'src': {'geometry': geo_src if ring else None, 'point': geo_src, 'gis': b['gis'], 'osm': f'way/{b["osm"]}' if b['osm'] else None},
        }
        if not ring:
            out['noPolygon'] = 'no outline in the collected data (point only)'
        buildings.append(out)
        prov_b.append({'id': b['id'], 'gis_building': b['gis'], 'gis_items': sorted(it['id'] for it in rows),
                       'source_urls': sorted({it['source_url'] for it in rows}), 'fetched_at': sorted({it['fetched_at'] for it in rows}),
                       'geometry': geo_src, 'osm': out['src']['osm']})
        # OSM cross-check
        o = osm.get(b['osm']) if b['osm'] else None
        if b['osm'] and not o:
            mismatches.append({'id': b['id'], 'what': 'osm way not in the cached answer', 'osm': b['osm']})
        if o:
            t = o['tags']
            if o['center'] and ring and not point_in(ring, o['center']) and metres(o['center'], centroid) > 25:
                mismatches.append({'id': b['id'], 'what': 'position', 'osm_center': o['center'], 'ours': centroid,
                                   'metres': round(metres(o['center'], centroid))})
            lv = t.get('building:levels')
            if floors and lv and str(floors) != lv:
                mismatches.append({'id': b['id'], 'what': 'floors', 'osm': lv, '2gis': floors})
            if floors and not lv:
                mismatches.append({'id': b['id'], 'what': 'floors missing in OSM', '2gis': floors})
            hn = t.get('addr:housenumber')
            ours = (b['address'] or {}).get('ru', '')
            if hn and not ours.lower().replace(' ', '').endswith(norm_house(hn)):
                mismatches.append({'id': b['id'], 'what': 'house number', 'osm': hn, 'ours': ours})
            nm = t.get('name', '')
            if b['kind'] == 'dorm' and nm and not any(ch.isdigit() for ch in nm):
                mismatches.append({'id': b['id'], 'what': 'name', 'osm': nm, 'ours': b['name']['ru']})
            num = re.search(r'№\s*(\d+[А-ЯA-Zа-я]?)', nm)
            ourn = re.search(r'№\s*(\d+[А-ЯA-Zа-я]?)', b['name']['ru'])
            if num and ourn and num.group(1).lower() != ourn.group(1).lower():
                mismatches.append({'id': b['id'], 'what': 'dormitory number', 'osm': nm, 'ours': b['name']['ru']})

    gis_to_b = {b['gis']: b['id'] for b in BUILDINGS if b['gis']}
    pois, prov_p = [], []
    for it in items:
        cats = [POI_CAT[p] for p in it['found_by'] if p in POI_CAT]
        if not cats or katu(it) or not it.get('point'):
            continue
        p = {'id': 'g' + it['id'], 'cat': cats[0], 'name': it['name'], 'address': it['address'], 'where': it.get('address_comment') or '',
             'at': pt(it['point']), 'hours': hours(it.get('schedule')), 'building': gis_to_b.get(it.get('building_id')),
             'src': {'gis': it['id']}}
        own = POI_NAMES.get(it['id'])
        if own:
            p['name'], p['nameKk'], p['aliases'] = own['ru'], own['kk'], own['aliases']
        pois.append(p)
        prov_p.append({'id': p['id'], 'gis_item': it['id'], 'source_url': it['source_url'], 'fetched_at': it['fetched_at']})
    pois.sort(key=lambda p: (p['cat'], p['id']))

    skipped = [{'gis_item': it['id'], 'name': it['name'], 'address': it['address'], 'why': 'not KATU / outside the campus area'}
               for it in items if it['id'] not in used and not katu(it) and not any(p in POI_CAT for p in it['found_by'])]
    for it in items:  # KATU branches we chose not to map: say why
        if katu(it) and it['id'] not in used:
            skipped.append({'gis_item': it['id'], 'name': it['name'], 'address': it['address'],
                            'why': 'KATU branch not mapped: conflicts with official sources (docs/kazatu-astana-buildings.md), owner to confirm'})

    now = datetime.now(timezone.utc).replace(microsecond=0).isoformat()
    data = {'version': 1, 'built_at': now, 'buildings': buildings, 'pois': pois}
    with open(OUT, 'w', encoding='utf-8') as f:
        json.dump(data, f, ensure_ascii=False, separators=(',', ':'))
        f.write('\n')
    prov = {
        'built_at': now,
        'rights': ('2GIS facts used with the written permission of 2GIS\'s director to the SIVA owner (all KZ cities, '
                   'organisations, data). Facts only: geometry, addresses, floors, hours, categories; no photos, reviews, '
                   'ratings or 2GIS branding. OSM data © OpenStreetMap contributors, ODbL 1.0.'),
        'collector': 'tools/campus-2gis/collect.py (≥3 s between requests, cached, browser User-Agent without personal data)',
        'pages': raw['pages'],
        'osm': osm_src,
        'buildings': prov_b,
        'pois': prov_p,
        'osm_mismatches': mismatches,
        'skipped': skipped,
    }
    with open(PROV, 'w', encoding='utf-8') as f:
        json.dump(prov, f, ensure_ascii=False, indent=1)
        f.write('\n')
    print(f'{len(buildings)} buildings ({sum(1 for b in buildings if b["polygon"])} with outline), {len(pois)} POIs, '
          f'{len(mismatches)} OSM mismatches -> {OUT}', file=sys.stderr)
    for m in mismatches:
        print('  ', json.dumps(m, ensure_ascii=False), file=sys.stderr)


if __name__ == '__main__':
    main()
