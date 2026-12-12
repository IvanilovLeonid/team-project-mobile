"""Run after ./build.sh web. Requires Python, Playwright and Chromium."""
import os, shutil, threading
from functools import partial
from datetime import date,timedelta
from http.server import ThreadingHTTPServer,SimpleHTTPRequestHandler
from pathlib import Path
from playwright.sync_api import sync_playwright
root=Path(__file__).resolve().parents[1]
server=ThreadingHTTPServer(('127.0.0.1',0),partial(SimpleHTTPRequestHandler,directory=str(root/'build/web')))
threading.Thread(target=server.serve_forever,daemon=True).start()
with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=os.getenv('CHROMIUM') or shutil.which('chromium'))
    p=browser.new_page(viewport={'width':390,'height':844},device_scale_factor=2,is_mobile=True,has_touch=True,locale='ru-RU')
    p.on('pageerror',lambda e: print(e))
    p.set_default_timeout(6000)
    def click(act):
        p.locator('[data-act="'+act+'"]').first.click()
    def shot(name):
        p.screenshot(path=str(root/'demo/screenshots'/('web-'+name+'.png')))
    p.goto('http://127.0.0.1:'+str(server.server_port))
    p.wait_for_selector('#start_date')
    shot('01-search')
    start=p.locator('#start_date').input_value()
    end=p.locator('#end_date').input_value()
    p.locator('#end_date').fill(start)
    click('search')
    assert 'позже' in p.inner_text('[role=alert]')
    shot('02-error')
    p.locator('#end_date').fill(end)
    p.select_option('#type',label='Стандарт')
    click('search')
    assert p.locator('.room').count()==1
    click('choose')
    assert '8400' in ''.join(p.inner_text('strong').split())
    shot('03-review')
    click('book')
    p.wait_for_selector('.ticket')
    shot('04-booked')
    p.reload()
    p.wait_for_selector('#count')
    click('mine')
    assert '203' in p.inner_text('.ticket')
    click('home')
    p.select_option('#type',label='Стандарт')
    click('search')
    assert 'Свободных номеров нет' in p.inner_text('main')
    click('mine')
    click('ask')
    click('cancel')
    assert 'пусто' in p.inner_text('main')
    click('home')
    click('search')
    assert p.locator('.room').count()==1
    for w,h in [(320,640),(720,360),(412,920)]:
        p.set_viewport_size(dict(width=w,height=h))
        click('home')
        assert p.evaluate('document.documentElement.scrollWidth <= innerWidth')
        click('search')
        assert p.evaluate('document.documentElement.scrollWidth <= innerWidth')
    print('PASS: invalid dates, filters, total, booking, reload, conflict, cancel, layouts')
    browser.close()
server.shutdown()
