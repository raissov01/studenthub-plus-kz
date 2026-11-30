# KATU timetable subgroup CI fix

Browser shard 3 at `9d3a777b` failed the Russian 360 px test for overriding subgroup Б with А for Python. The test read the mock’s latest PUT immediately after the click, before the mock recorded the asynchronous subject update. The recorded payload was the previous group-wide Б selection.

The test now waits for the subgroup PUT response, verifies its success and exact captured payload, and checks that the Python А button becomes selected after the timetable refresh. The existing week assertions still check that each subject displays one class.

The local production build passed. The focused Playwright run passed 12 of 12 cases with one worker, covering three repetitions each at Kazakh 360 and 390 px and Russian 360 and 390 px. Both local test servers stopped when Playwright exited.
