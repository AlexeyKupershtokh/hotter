"""Optional browser smoke checks and PNG export of the local report."""

import zipfile

from playwright.sync_api import sync_playwright

from run import out

with sync_playwright() as pw:
    browser = pw.chromium.launch(channel="chrome", headless=True)
    page = browser.new_page(
        viewport={"width": 1190, "height": 975}, device_scale_factor=1
    )
    errors = []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.goto((out / "index.html").as_uri())
    page.wait_for_selector("#charts article", timeout=6000)
    assert not errors, errors
    assert page.locator("article").count() == 40
    assert page.locator("nav a.new").count() == 9
    assert page.locator("article .trace-note a[href]").count() == 40
    for label in ("Evict/TinyLFU", "Evict/S3-FIFO"):
        assert page.locator("article .legend button", has_text=label).count() == 40
    assert page.locator("article [data-line]").count() == 520
    assert page.locator("article [data-pos]").count() == 320
    print(page.locator("#subtitle").inner_text())
    page.locator("#overview").screenshot(path=out / "overview.png")
    ids = page.locator("article").evaluate_all("els=>els.map(e=>e.id)")
    with zipfile.ZipFile(
        out / "charts.zip", "w", compression=zipfile.ZIP_DEFLATED
    ) as z:
        for i, k in enumerate(ids, 1):
            page.locator("#" + k).evaluate("e=>e.scrollIntoView({block:'center'})")
            png = page.locator("#" + k + " .shot").screenshot()
            z.writestr(f"{i:02d}-{k}.png", png)
            if k in ["msrproxy", "ds1", "p8", "rnha", "think3"]:
                (out / (k + ".png")).write_bytes(png)
        for file in (
            "index.html",
            "overview.png",
            "by-trace.csv",
            "summary.csv",
            "all.csv",
        ):
            z.write(out / file, file)
    page.locator('[data-preset="fresh"]').click()
    assert page.locator("#ds1 [data-line]").count() == 7
    page.select_option("#baseline", label="Hotter")
    assert page.locator("#delta").is_checked()
    assert page.locator("#ds1 [data-line]").count() == 7
    page.locator('[data-preset="reserve"]').click()
    assert page.locator("#ds1 [data-line]").count() == 2
    page.locator("#delta").uncheck()
    page.locator('[data-preset="all"]').click()
    with page.expect_download() as ev:
        page.locator("#save").click()
    assert len(ev.value.path().read_text().splitlines()) == 4481
    with page.expect_download() as ev:
        page.locator("#ds1 .export").click()
    svg = ev.value.path().read_text(encoding="utf-8")
    assert (
        "<polyline" in svg
        and "Evict/TinyLFU" in svg
        and "Evict/S3-FIFO" in svg
        and "ERP" in svg
    )
    page.set_viewport_size({"width": 370, "height": 780})
    page.wait_for_timeout(200)
    print("Mobile width", page.evaluate("document.documentElement.scrollWidth"))
    assert page.evaluate("document.documentElement.scrollWidth<=370")
    assert not errors, errors
    browser.close()
