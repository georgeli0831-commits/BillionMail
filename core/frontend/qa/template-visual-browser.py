"""Isolated template workflow. Playwright intercepts every request, including AI."""
import argparse
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

ORIGIN = 'http://127.0.0.1:4360'
AI_PATH = '/template/ai-template/fixture-chat'
TITLE = 'Requested samples · {{company}}'
SAMPLE = '''<!doctype html><html lang="en"><head><title>Samples</title>
<style>td {color:#25633f}</style></head><body>
<table width="600"><tr><td><p>Dear {{contact}},</p>
<p>Thanks for visiting our stand.</p><a href="https://example.invalid/info">Catalog</a>
<img alt="Caption" src="https://example.invalid/pixel" onerror="window.bad=1">
<form action="https://example.invalid"><input></form>
<script>window.bad=1</script></td></tr></table></body></html>'''


def exercise(browser, root, preset, width, shots):
    violations, updates, rows = [], [], []
    chat = {'id': 1, 'add_type': 2, 'temp_name': 'AI sample', 'chat_id': 'fixture-chat',
            'subject': '', 'html_content': '', 'create_time': 1700000000}
    rows.append(chat)

    def route_handler(route):
        req = route.request
        url = urlsplit(req.url)
        path = url.path

        def ok(value):
            return route.fulfill(json=dict(code=0, success=True, data=value, msg='fixture'))

        try:
            assert url.scheme + '://' + url.netloc == ORIGIN
            if path in ('/template', AI_PATH):
                html = (root / 'index.html').read_text().replace(
                    '<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', '')
                return route.fulfill(body=html, content_type='text/html')
            if path == '/api/languages/get':
                return ok(dict(current_language='zh', available_languages=[dict(cn='简体中文', name='zh')]))
            if path == '/api/settings/get_version':
                return ok({'version': 'fixture'})
            if path == '/api/okwhip/v1/sourcing/batches/mail_amanda_inbox':
                assert req.post_data_json == {'action': 'status'}
                return ok(dict(revision='fixture', unread=0, last_sync=1700000000, sync_error=False,
                               auto_sync=True, ai_enabled=False))
            if path == '/api/email_template/list':
                return ok(dict(list=rows, total=len(rows)))
            if path == '/api/email_template/create':
                row = req.post_data_json
                assert row['add_type'] == 0 and row['subject'] == TITLE, (row['add_type'],row['subject'])
                rows.append(dict(row, id=2, create_time=1700000000))
                updates.append('create')
                return ok({})
            if path == '/api/email_template/update':
                assert req.post_data_json['id'] == 2
                rows[1].update(req.post_data_json)
                updates.append('update')
                return ok({})
            if path == '/api/askai/chat/get_html':
                return ok(chat)
            if path == '/api/askai/chat/info':
                return ok(dict(messages=[], domain='draft.local.invalid', chatId='fixture-chat'))
            if path == '/api/askai/supplier/models':
                return ok([dict(supplierName='Fixture', modelId='synthetic', title='Synthetic')])
            if path == '/api/askai/chat/chat':
                assert req.post_data_json['modelId'] == 'synthetic'
                chat['html_content'] = SAMPLE
                updates.append('generate')
                return route.fulfill(body='data: {"content":"sample"}\n\ndata: [DONE]\n\n',
                                     content_type='text/event-stream')
            if path == '/api/askai/chat/modify_html':
                chat['html_content'] = req.post_data_json['content']
                updates.append('modify')
                return ok({})
            assert req.method == 'GET' and not path.startswith('/api/')
            asset = (root / path.lstrip('/')).resolve()
            assert asset.is_relative_to(root) and asset.is_file()
            return route.fulfill(path=asset)
        except Exception as error:
            violations.append((path, str(error)[:90]))
            return route.abort()

    ctx = browser.new_context(**preset, service_workers='block')
    ctx.route('**/*', route_handler)
    ctx.route_web_socket('**/*', lambda ws: (violations.append('socket'), ws.close()))
    page = ctx.new_page()
    page.set_default_timeout(6500)
    page.on('pageerror', lambda err: violations.append(str(err)[:140]))
    page.add_init_script("""if (window === window.top)
        localStorage.setItem('UserStore',JSON.stringify({login:{
          token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    body = page.frame_locator('iframe[title="可视编辑正文"]').locator('body')

    def click(label):
        page.get_by_role('button', name=label, exact=True).click()

    def snapshot(name):
        assert page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth + 1 &&
          [...document.querySelectorAll('.template-widget,.mail-studio,.view-area,.template-home')]
             .every(e => e.scrollWidth <= e.clientWidth + 1)"""), (name, width, 'horizontal overflow',page.evaluate("""()=>[innerWidth,document.documentElement.scrollWidth,...[...document.querySelectorAll('.template-widget,.mail-studio,.view-area,.template-home')].map(e=>[e.className,e.scrollWidth,e.clientWidth])]"""))
        if shots:
            page.screenshot(path=shots / f'{browser.browser_type.name}-{name}-{width}.png',
                            animations='disabled', scale='css')

    def select(paragraph):
        paragraph.evaluate("""el => {
           const owner=el.ownerDocument;owner.body.focus();
           const sel=owner.getSelection(), r=owner.createRange();
           r.selectNodeContents(el);sel.removeAllRanges();sel.addRange(r)
        }""")

    try:
        page.goto(ORIGIN+'/template')
        click('可视新建模板')
        page.locator('.template-widget input').first.fill('Trade show')
        page.get_by_label('邮件标题', exact=True).fill('Requested samples · ')
        click('标题加公司')
        expect(page.get_by_label('邮件标题', exact=True)).to_have_value(TITLE)
        click('Dear 称呼')
        expect(body).to_contain_text('Dear {{contact}},')
        expect(page.get_by_label('邮件标题', exact=True)).to_have_value(TITLE)
        click('公司')
        expect(body).to_contain_text('{{company}}')
        expect(page.get_by_label('邮件标题', exact=True)).to_have_value(TITLE)
        click('撤销')
        expect(body).not_to_contain_text('{{company}}')
        expect(page.get_by_label('邮件标题', exact=True)).to_have_value(TITLE)
        click('重做')
        expect(body).to_contain_text('{{company}}')
        expect(page.get_by_label('邮件标题', exact=True)).to_have_value(TITLE)
        click('HTML 源码')
        page.get_by_label('HTML 源码', exact=True).fill(SAMPLE)
        click('可视编辑')
        expect(body.locator('table')).to_have_count(1)
        expect(body.locator('script,form,input,img[src],a[href]')).to_have_count(0)
        select(body.locator('p').last)
        click('加粗')
        expect(body.locator('b,strong,span[style*="bold"]')).to_contain_text('Thanks')
        snapshot('visual')
        page.locator('.view-modes').get_by_role('button',name='预览',exact=True).click()
        expect(page.frame_locator('iframe[title="邮件预览"]').locator('body')).to_contain_text('Thanks')
        click('保存模板')
        expect(page.locator('.template-widget')).to_have_count(0)
        assert 'https://example.invalid/info' in rows[1]['html_content']
        assert 'https://example.invalid/pixel' in rows[1]['html_content']
        assert all(x not in rows[1]['html_content'] for x in ['onerror', '<script', '<form', 'data-visual-resource'])
        if width <= 1000:
            page.locator('article', has_text='Trade show').get_by_text('编辑', exact=True).click()
        else:
            page.get_by_text('Trade show', exact=True).click()
        expect(body).to_contain_text('Thanks')
        select(body.locator('p').last)
        page.keyboard.insert_text('One more note ' + 'Y'*500)
        expect(body).to_contain_text('One more note')
        snapshot('long')
        click('保存模板')
        expect(page.locator('.template-widget')).to_have_count(0)
        assert 'One more note' in rows[1]['html_content'], rows[1]['html_content'][:310]
        page.goto(ORIGIN+AI_PATH)
        expect(body).to_have_attribute('contenteditable', 'true')
        page.locator('.question-input textarea').first.fill('Draft a sample request')
        click('AI 写草稿')
        expect(body).to_contain_text('Thanks')
        select(body.locator('p').last)
        page.keyboard.insert_text('Manually edited.')
        expect(body).to_contain_text('Manually edited.')
        snapshot('ai')
        click('保存邮件草稿')
        expect(page.get_by_text('草稿已保存，未发送邮件。')).to_be_visible()
        page.reload()
        expect(body).to_contain_text('Manually edited.')
        assert updates == ['create', 'update', 'generate', 'modify'], updates
        assert not violations, violations
        print(browser.browser_type.name, width, 'passed: fields, undo/redo, format, preview, '
              'preserved links, long text, AI draft, manual edit, reopen, 0 outgoing requests', flush=True)
    except Exception:
        print(violations, updates, page.locator('body').inner_text()[-670:], flush=True)
        if shots:
            page.screenshot(path=shots / f'failed-{browser.browser_type.name}-{width}.png', scale='css')
        raise
    finally:
        ctx.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Assertions required')
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', type=Path)
    parser.add_argument('--engine', choices=('webkit', 'chromium'), default='chromium')
    parser.add_argument('--width', type=int, nargs='+', default=[1280, 768, 375])
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        browser = getattr(pw, args.engine).launch()
        try:
            for size in args.width:
                preset = {}
                if args.engine == 'webkit' and size in (768, 375):
                    preset = dict(pw.devices['iPad Mini' if size == 768 else 'iPhone X'])
                preset['viewport'] = dict(width=size, height=812 if size == 375 else 960)
                exercise(browser, args.dist.resolve(), preset, size, args.screenshots)
        finally:
            browser.close()
