# How the fixtures were made

Real sheets from the university's archives (downloaded 2026-11-27, not committed) went through `anon.py`:
teacher cells become «Оқытушы N.Т.», the «Идентификаторлық код» column and anything that looks like a Zoom
login / password become zeros, the rows above the tables keep only group codes, programmes and the title, rows
below the last class (signatures) are dropped. The script refuses nothing by itself: it prints `LEAK` for every
real teacher-name token still found in a fixture (it must print `leaks 0`).

    python3 -m venv v && v/bin/pip install xlrd openpyxl
    # x/<zip>/ = the unpacked archives (cp866 names decoded), see fixtures.spec.json
    v/bin/python make/anon.py make/fixtures.spec.json
    v/bin/python make/mkxl.py ibdt.json ibdt.xlsx     # the .xlsx reader fixture (merged weekday cells)
