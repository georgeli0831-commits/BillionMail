"""Local-only owner rehearsal. Intercept every request; never enable or call a delivery service."""
import argparse
from pathlib import Path
from runpy import run_path
from urllib.parse import urlsplit
from uuid import UUID

from openpyxl import load_workbook
from playwright.sync_api import sync_playwright, expect

manual = run_path(str(Path(__file__).with_name('mail-manual-browser.py')))
origin, routes = manual['ORIGIN'], manual['fixture']
addresses = [f'p{i}@example.invalid' for i in range(4)]
people = [('Alice', 'Bridge'), ('', 'Lake'), ('', ''), ('Skip', 'Unused')]


class Rehearsal(manual['ManualFixture']):
    previews = 0
    generated = 0

    def mail(self, action, inp):
        if action == 'status':
            return dict(super().mail(action, inp), enabled=True, block_reason='')
        if action == 'ai_draft':
            assert inp == dict(scenario='intro', tone='short', audience='general', language='en', confirmed=True)
            self.generated += 1
            return dict(subject='For {{company}}', body='Hi {{contact}},\n\nMay I send details?')
        if action == 'preview':
            assert inp['batch_reviewed'] and inp['review_id'] == 1
            assert inp['recipients'] == addresses[:3]
            assert inp['personalized'] == [
                dict(recipient=addresses[0], subject='For Bridge today', body='Dear Alice,\n\nHere is the guide.'),
                dict(recipient=addresses[1], subject='Lake only', body='Dear Lake,\n\nHere is the guide.'),
                dict(recipient=addresses[2], subject='For your team today', body='Hello,\n\nHere is the guide.')]
            self.previews += 1
            response = self.mail('status', {'review_id': 1})
            response.update({k: v for k, v in inp.items() if k != 'batch_reviewed'})
            response.update(footer='Fixture, opt out here.', expires_at=self.now+600,
                            fingerprint=str(self.now+600) + '.' + 'c'*64)
            return response
        assert 'dispatch' not in action and 'send' not in action.replace('send_index', '')
        return super().mail(action, inp)

    def intercept(self, route):
        req = route.request
        path = urlsplit(req.url).path
        # The synthetic host only serves HTTP. Prevent WebKit from upgrading
        # local asset URLs; every request still goes through the strict fixture.
        if req.url == origin + '/market?mode=amanda' and req.method == 'GET':
            raw = (self.root / 'index.html').read_bytes().replace(
                b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
            return route.fulfill(body=raw, content_type='text/html')
        if req.url == origin + '/api/email_template/all' and req.method == 'GET':
            html = ('<style>p{color:red}</style><p>Dear {{contact}},</p><p>Here is the <b>guide</b>.</p>'
                    '<script>window.untrusted=1</script><p hidden>private</p>'
                    '<img src="https://never.example.invalid/pixel" onerror="window.untrusted=1">')
            return route.fulfill(json=dict(code=0, success=True, data=[
                dict(id=1, temp_name='Guide', subject='For {{company}} today', html_content=html),
                dict(id=2, temp_name='Short', subject='', html_content='<p>Please review the guide.</p>'),
                dict(id=3, temp_name='Generic', subject='Catalog for {{company}}',
                     html_content='<p>Hi there,<br><br>Please check.</p>')]))
        if path != routes['BATCH'] + 'manual_submit':
            return super().intercept(route)
        assert req.url == origin + path and req.method == 'POST'
        data = req.post_data_json
        assert set(data) == {'addresses', 'idempotency_key'} and UUID(data['idempotency_key']).version == 4
        assert data['addresses'].splitlines() == addresses[:3] and not self.saved
        self.saved.append(addresses[:3])
        rows = [dict(email=a, delivery_address=a, status='eligible', company_ids=[],
                     reason='opt_in_without_matching_send') for a in addresses[:3]]
        return route.fulfill(json=dict(code=0, success=True, data=dict(
            id=1, batch_id=0, created_by=1, created_at=self.now, status='pending_review',
            recipient_count=len(rows), snapshot=dict(batch_id=0, rows=rows))))


def exercise(browser, device, width, dist, out):
    server = Rehearsal(dist)
    context = browser.new_context(**device, service_workers='block')
    context.route('**/*', server.intercept)
    context.route_web_socket('**/*', lambda socket: socket.close())
    page = context.new_page()
    page.set_default_timeout(7500)
    page.on('pageerror', lambda e: server.violations.append(str(e)[:140]))
    page.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")

    def button(name):
        return page.get_by_role('button', name=name, exact=True)

    def snap(name):
        assert not server.violations, server.violations
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth + 1'), name
        page.screenshot(path=out / f'{name}-{width}.png', animations='disabled', scale='css')

    try:
        page.goto(origin + '/market?mode=amanda')
        sheet = page.locator('.sheet-picker:visible')
        with page.expect_download() as download:
            sheet.get_by_text('下载模板', exact=True).click()
        file = out / f'customers-{width}.xlsx'
        download.value.save_as(file)
        book = load_workbook(file)
        for addr, (contact, company) in zip(addresses, people):
            book.active.append([addr, contact, company, 'Exhibition', ''])
        book.save(file)
        book.close()
        sheet.locator('input[type=file]').set_input_files(file)
        expect(sheet.locator('.sheet-row').first).to_contain_text('Alice')
        sheet.get_by_text('全选本次导入（4）', exact=True).click()
        sheet.locator('.sheet-row').last.locator('.n-checkbox').click()
        snap('import')
        # Choosing a template should preview it immediately without applying it.
        button('套用邮件模板').click()
        page.get_by_label('选择已有邮件模板').select_option('3')
        toggle = page.locator('.template-picker .n-checkbox', has_text='按客户称呼')
        expect(toggle).to_have_attribute('aria-checked', 'true')
        button('预览 ' + addresses[1]).click()
        sample = page.locator('.recipient-sample')
        expect(sample.locator('h4')).to_have_text('Catalog for Lake')
        expect(sample.locator('pre')).to_have_text('Dear Lake,\n\nPlease check.')
        assert not server.writes and not server.saved
        button('关闭预览').click()
        expect(sample).to_be_hidden()
        toggle.click()
        expect(page.locator('.template-picker pre')).to_have_text('Hi there,\n\nPlease check.')
        page.get_by_label('选择已有邮件模板').select_option('2')
        expect(toggle).to_have_attribute('aria-checked', 'false')
        expect(button('保存草稿')).to_be_disabled()
        button('预览 ' + addresses[0]).click()
        expect(sample).to_contain_text('模板预览，尚未套用')
        expect(sample).to_contain_text('Alice · Bridge')
        expect(sample).to_contain_text('Fixture Company')
        expect(sample).to_contain_text('Fixture Address')
        expect(sample).to_contain_text('回复至')
        expect(sample).to_contain_text('退订链接')
        expect(sample.locator('pre')).to_have_text('Please review the guide.')
        assert not server.writes and not server.saved
        button('套用模板并编辑').click()
        expect(sample).to_be_hidden()
        button('补全标题和称呼').click()
        expect(page.get_by_label('Amanda 邮件主题', exact=True)).to_have_value('A quick question for 【公司】')
        expect(page.get_by_label('Amanda 纯文本正文', exact=True)).to_have_value('Dear 【联系人】,\n\nPlease review the guide.')
        button('保存草稿').click()
        expect(page.locator('.save-note')).to_contain_text('共用草稿已保存')
        assert server.drafts['amanda']['subject'] == 'A quick question for {{company}}'
        assert server.drafts['amanda']['body'] == 'Dear {{contact}},\n\nPlease review the guide.'
        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 3 人', exact=True)).to_be_visible()
        expect(page.locator('.save-note')).to_contain_text('名单草稿已加密保存')
        assert server.batches[(1,)]['draft']['copies'][0]['subject'] == 'A quick question for Bridge'
        button('下一步 · 写邮件').click()
        expect(button('AI 个性化拟稿')).to_be_in_viewport()
        button('AI 个性化拟稿').click()
        button('生成草稿').click()
        button('确认替换现有正文').click()
        title = page.get_by_label('Amanda 邮件主题', exact=True)
        body = page.get_by_label('Amanda 纯文本正文', exact=True)
        expect(title).to_have_value('For 【公司】')
        title.fill('For  today')
        title.evaluate('(e)=>e.setSelectionRange(4,4)')
        button('标题插入公司').click()
        expect(title).to_have_value('For 【公司】 today')
        button('一键称呼').click()
        button('一键称呼').click()
        expect(body).to_have_value('Dear 【联系人】,\n\nMay I send details?')
        body.fill('Dear 【联系人】,\n\nHere is the guide.')
        snap('common')
        editor = page.locator('.personal-copy')
        expect(editor.locator('input')).to_have_value('For Bridge today')
        expect(editor.locator('textarea')).to_have_value('Dear Alice,\n\nHere is the guide.')
        button('下一封').click()
        expect(editor.locator('textarea')).to_have_value('Dear Lake,\n\nHere is the guide.')
        editor.locator('input').fill('Lake only')
        button('下一封').click()
        expect(editor.locator('textarea')).to_have_value('Hello,\n\nHere is the guide.')
        snap('fallback')
        button('套用邮件模板').click()
        page.get_by_label('选择已有邮件模板').select_option('1')
        expect(toggle).to_have_count(0)
        expect(page.locator('.template-picker pre')).to_have_text('Dear 【联系人】,\n\nHere is the guide.')
        assert not page.evaluate('!!window.untrusted')
        button('替换共用草稿').click()
        expect(body).to_have_value('Dear 【联系人】,\n\nHere is the guide.')
        check = page.locator('.n-checkbox', has_text='我已核对本批')
        preview = button('预览并审核邮件')
        expect(preview).to_be_disabled()
        check.click()
        title.fill('For 【公司】 tomorrow')
        expect(preview).to_be_disabled()
        title.fill('For 【公司】 today')
        check.click()
        preview.click()
        expect(page.locator('.personal-review article')).to_have_count(3)
        expect(page.locator('.personal-review')).not_to_contain_text(addresses[3])
        snap('review')
        button('返回修改').click()
        expect(preview).to_be_disabled()
        assert server.generated == server.previews == 1 and not server.violations
        print(width, 'passed, XLSX to AI, title cursor, greeting, manual edits, HTML import, preview, return, no dispatch', flush=True)
    except Exception:
        print('fixture', server.violations, page.locator('body').inner_text()[-1100:], flush=True)
        raise
    finally:
        context.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Assertions required')
    parser = argparse.ArgumentParser()
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', required=True, type=Path)
    parser.add_argument('--engine', choices=('chromium', 'webkit'), default='chromium')
    args = parser.parse_args()
    args.screenshots.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        browser = getattr(pw, args.engine).launch()
        try:
            for width, preset in [(1280, None), (768,'iPad Mini'), (375,'iPhone X')]:
                device = dict(pw.devices[preset]) if preset else {}
                device['viewport'] = dict(width=width, height=970 if width>400 else 812)
                exercise(browser, device, width, args.dist.resolve(), args.screenshots)
        finally:
            browser.close()
