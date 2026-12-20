"""Download and fill the real template, then exercise the local picker without sending."""
import argparse
import hashlib
from pathlib import Path
from runpy import run_path

from openpyxl import load_workbook
from playwright.sync_api import expect, sync_playwright

fixture = run_path(str(Path(__file__).with_name('mail-quick-browser.py')))
ORIGIN = fixture['ORIGIN']


class ImportFixture(fixture['Fixture']):
    queries = 0
    fail = False

    def intercept(self, route):
        # WebKit upgrades loopback HTTP assets to HTTPS. Remove that directive
        # for the synthetic document only. Every request stays intercepted.
        if route.request.method == 'GET' and route.request.url == ORIGIN + '/market?mode=amanda':
            raw = (self.root / 'index.html').read_bytes()
            raw = raw.replace(b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
            return route.fulfill(body=raw, content_type='text/html; charset=utf-8')
        return super().intercept(route)

    def mail(self, action, inp):
        if action != 'send_index':
            return super().mail(action, inp)
        assert inp == {}
        self.queries += 1
        if self.fail:
            return {}
        salt = 'a' * 32

        def key(address):
            return hashlib.sha256((salt + ':' + address).encode()).hexdigest()

        return dict(salt=salt, rows=[
            dict(key=key('buyer1@example.invalid'), sent_at=self.now, pending=False),
            dict(key=key('buyer3@example.invalid'), sent_at=0, pending=True)], companies=[
            dict(key=key('buyer2@example.invalid'), company_id=10, quoted_group=True,
                 inquiry_group=True, sent_at=self.now-200, received_at=self.now-100,
                 owner_group=9, owner_version=1),
            dict(key=key('buyer700@example.invalid'), company_id=10, quoted_group=True,
                 inquiry_group=True, sent_at=self.now-200, received_at=self.now-100,
                 owner_group=9, owner_version=1),
            dict(key=key('buyer4@example.invalid'), company_id=0)])


def exercise(browser, root, width, folder, device):
    server = ImportFixture(root)
    server.groups[9] = dict(id=9, name='负责人 · Demo', count=1, version=1)
    context = browser.new_context(**{**device, 'viewport': dict(width=width, height=1000)},
                                  service_workers='block')
    context.route('**/*', server.intercept)
    if hasattr(context, 'route_web_socket'):
        context.route_web_socket('**/*', lambda sock: sock.close())
    page = context.new_page()
    page.set_default_timeout(9500)
    page.on('pageerror', lambda exc: server.violations.append(str(exc)[:120]))
    page.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    try:
        page.goto(ORIGIN + '/market?mode=amanda')
        sheet = page.locator('.sheet-picker:visible')
        with page.expect_download() as event:
            sheet.get_by_text('下载模板', exact=True).click()
        download = event.value
        assert download.suggested_filename == 'OK-Whip-收件人导入模板.xlsx'
        blank = folder / download.suggested_filename
        download.save_as(blank)
        workbook = load_workbook(blank)
        ws = workbook.active
        assert ws.max_row == 1 and [c.value for c in ws[1]] == ['邮箱', '联系人', '公司', '来源', '备注']
        for i in range(1, 701):
            address = f'buyer{i}@example.invalid'
            ws.append([address.upper() if i == 1 else address, f'联系人{i}', f'示例公司{i}', '展会', ''])
        ws.append(['buyer1@example.invalid'])
        ws.append(['invalid address'])
        filled = folder / 'synthetic.xlsx'
        workbook.save(filled)
        workbook.close()
        upload = sheet.locator('input[type=file]')
        upload.set_input_files(filled)
        rows = sheet.locator('.sheet-row')
        expect(rows.first).to_contain_text('联系人1')
        expect(sheet.locator('.contact-column')).to_contain_text('第 2 列 · 联系人')
        expect(sheet.locator('.personal-fields')).to_contain_text('有联系人 700 人')
        expect(sheet.locator('.personal-fields')).to_contain_text('有公司名 700 人')
        expect(rows.first).to_contain_text('示例公司1')
        expect(rows.first).to_contain_text('已发过')
        expect(rows.nth(1)).to_contain_text('未查到发送记录')
        expect(rows.nth(2)).to_contain_text('结果待核实')
        expect(sheet.get_by_text('未查到 698', exact=True)).to_be_visible()
        search = sheet.get_by_placeholder('搜索邮箱、联系人或公司')
        search.fill('联系人700')
        expect(rows).to_have_count(1)
        sheet.get_by_text('全选本次导入（700）', exact=True).click()
        expect(sheet).to_contain_text('已选 700 / 700')
        expect(sheet).to_contain_text('699 人不在当前筛选结果中')
        history = sheet.get_by_label('已选邮箱的公司往来')
        for value in ('已关联 1 家', '官网询盘、已报价', '负责人 · Demo', '收到来信',
                      'buyer2@example.invalid', 'buyer700@example.invalid', '1 个邮箱关联多家公司'):
            expect(history).to_contain_text(value)
        rows.first.locator('.n-checkbox').click()
        expect(sheet).to_contain_text('已选 699 / 700')
        expect(history).not_to_contain_text('buyer700@example.invalid')
        search.fill('')
        expect(rows.first).to_contain_text('已发过')
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth + 1')
        pages = sheet.locator('.n-pagination')
        assert pages.evaluate('el => el.scrollWidth <= el.clientWidth + 1')
        pages.get_by_text('2', exact=True).click()
        expect(rows.first).to_contain_text('buyer21@example.invalid')
        expect(rows.first.get_by_role('checkbox')).to_have_attribute('aria-checked', 'true')
        pages.get_by_text('1', exact=True).click()
        expect(rows.first).to_contain_text('已发过')
        page.screenshot(path=folder / f'import-{width}.png', full_page=True)
        sheet.get_by_text('只选未查到记录（698）', exact=True).click()
        expect(sheet).to_contain_text('已选 698 / 700')
        for i, checked in enumerate(('false', 'true', 'false')):
            expect(rows.nth(i).get_by_role('checkbox')).to_have_attribute('aria-checked', checked)
        # Search and exclusion are scoped to matching rows, retaining all others.
        search.fill('联系人700')
        sheet.get_by_text('取消当前勾选（1）', exact=True).click()
        expect(sheet).to_contain_text('已选 697 / 700')
        sheet.get_by_text('全选当前结果（1）', exact=True).click()
        expect(sheet).to_contain_text('已选 698 / 700')
        sheet.get_by_text('清除筛选', exact=True).click()
        expect(search).to_have_value('')
        expect(rows.nth(1).get_by_role('checkbox')).to_have_attribute('aria-checked', 'true')
        assert server.queries == 1
        server.fail = True
        upload.set_input_files(filled)
        expect(sheet).to_contain_text('核对失败')
        expect(rows.first).to_contain_text('未核实')
        assert not sheet.get_by_text('只选未查到记录', exact=False).count()
        server.fail = False
        sheet.get_by_text('重新核对', exact=True).click()
        expect(rows.first).to_contain_text('已发过')
        assert server.queries == 3
        # A custom list has an unknown contact header. Never silently choose
        # an arbitrary name or turn a formula or missing cell into a greeting.
        custom = folder / 'custom.xlsx'
        workbook = load_workbook(blank)
        ws = workbook.active
        ws.delete_rows(1)
        ws.append(['邮箱', '采购代表', '公司', '来源'])
        ws.append(['local1@example.invalid', 'Avery', 'Brand A', 'Show'])
        ws.append(['local2@example.invalid', '', 'Brand B', 'Show'])
        ws.append(['local3@example.invalid', 'Riley', '', '=1+1'])
        workbook.save(custom)
        workbook.close()
        upload.set_input_files(custom)
        expect(sheet.get_by_text('缺联系人 3 人', exact=True)).to_be_visible()
        expect(sheet).to_contain_text('未查到 3')
        expect(rows.first).not_to_contain_text('Avery')
        sheet.get_by_text('全选本次导入（3）', exact=True).click()
        sheet.locator('.contact-column .n-base-selection').click()
        page.get_by_text('第 2 列 · 采购代表', exact=True).click()
        expect(sheet).to_contain_text('已选 0 / 3')
        expect(rows.first).to_contain_text('Avery')
        expect(rows.nth(2)).to_contain_text('Riley')
        expect(rows.nth(1)).to_contain_text('未填联系人')
        expect(rows.nth(2)).to_contain_text('未填公司')
        expect(sheet).to_contain_text('缺公司 1 人')
        sheet.get_by_text('全选本次导入（3）', exact=True).click()
        sheet.get_by_text('缺联系人 1 人', exact=True).click()
        expect(rows).to_have_count(1)
        expect(rows.first).to_contain_text('local2@example.invalid')
        sheet.get_by_text('取消当前勾选（1）', exact=True).click()
        sheet.get_by_text('缺公司 1 人', exact=True).click()
        expect(rows).to_have_count(1)
        expect(rows.first).to_contain_text('Riley')
        sheet.get_by_text('取消当前勾选（1）', exact=True).click()
        sheet.get_by_text('清除筛选', exact=True).click()
        expect(sheet).to_contain_text('已选 1 / 3')
        expect(sheet.locator('.next-step')).to_contain_text('核对并保存所选名单')
        expect(rows.first.get_by_role('checkbox')).to_have_attribute('aria-checked', 'true')
        assert server.queries == 4
        assert sheet.evaluate('el => el.scrollWidth <= el.clientWidth + 1')
        sheet.locator('.personal-fields').scroll_into_view_if_needed()
        page.screenshot(path=folder / f'fields-{width}.png')
        # Also exercise CSV auto recognition with an English first name header.
        upload.set_input_files(dict(name='names.csv', mimeType='text/csv', buffer=(
            'First Name,E-mail,Company Name\nTaylor,taylor@example.invalid,Brand C\n').encode()))
        expect(rows.first).to_contain_text('Taylor')
        expect(rows.first).to_contain_text('Brand C')
        expect(sheet).to_contain_text('未查到 1')
        assert server.queries == 5
        assert not server.violations and not server.writes, (server.violations, server.writes)
        print(width, 'passed: XLSX, 702 rows, 700 unique, 1 sent, 1 pending, 698 unmatched; 700 -> 699 -> 698; bad index fails visibly, manual + automatic name mapping, missing fields, scoped selection')
    except Exception:
        page.screenshot(path=folder / f'fail-{width}.png', full_page=True)
        print(server.violations, page.locator('body').inner_text()[:660])
        raise
    finally:
        context.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Run without -O: assertions are required')
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', type=Path, required=True)
    parser.add_argument('--engine', choices=['webkit', 'chromium'], default='chromium')
    args = parser.parse_args()
    args.screenshots.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        browser = getattr(pw, args.engine).launch()
        try:
            for viewport in (1280, 768, 375):
                preset = {375: 'iPhone X', 768: 'iPad Mini'}.get(viewport)
                device = pw.devices[preset] if preset and args.engine == 'webkit' else {}
                exercise(browser, args.dist.resolve(), viewport, args.screenshots, device)
        finally:
            browser.close()
