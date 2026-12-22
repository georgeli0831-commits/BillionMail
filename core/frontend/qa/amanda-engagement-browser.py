"""Run against a local build only. No live browser profile, DNS, or mail transport."""
import argparse
from pathlib import Path
from runpy import run_path

from playwright.sync_api import expect, sync_playwright

design = run_path(str(Path(__file__).with_name('amanda-design-browser.py')))


class Fixture(design['DesignFixture']):
    reads = 0
    group_writes = 0

    def group_result(self, inp):
        if inp['action'] == 'add':
            assert inp == dict(action='add', group_id=4, confirmed=True,
                               version=1, recipients=['anna@example.invalid', 'chris@example.invalid'])
            self.group_writes += 1
            self.members[4] = inp['recipients']
            self.groups[4].update(count=2, version=2)
            return super().group_result(dict(action='members', group_id=4))
        return super().group_result(inp)

    def mail(self, action, inp):
        if action == 'status':
            return dict(super().mail(action, inp), tracking_available=True)
        if action == 'preview':
            assert inp['tracking'] is True
            assert 'tracked_slots' not in inp
            return dict(super().mail(action, inp), tracked_slots=[4])
        if action != 'engagement':
            return super().mail(action, inp)
        assert inp == {}
        self.reads += 1

        def row(i, name, company, opened=0, clicked=0, **values):
            sent_at = 1797901200 - 3600 * i
            result = dict(reference='ws-' + str(i).zfill(32),
                          campaign_id='ws-' + 'a' * 32, channel='directmail',
                          variant='A' if i in (1, 2, 4) else 'B',
                          recipient=name + '@example.invalid', company=company, review_id=7,
                          subject='OK Whip | Food service catalog for ' + company, sent_at=sent_at,
                          tracked=True, opens=opened, last_open=sent_at + 1200 if opened else 0,
                          replied=False, automated=0, suppressed=False,
                          links=[dict(label='Product catalog', url='https://okwhipwholesale.com/products',
                                      clicks=clicked, last_click=sent_at + 1400 if clicked else 0),
                                 dict(label='WhatsApp', url=design['chat'], clicks=0, last_click=0)])
            result.update(values)
            return result

        return dict(enabled=True, truncated=False, rows=[
            row(1, 'anna', 'Bridge Kitchen', 2, 2, replied=True),
            row(2, 'cameron', 'Lakeside Catering', 1),
            row(3, 'drew', 'Pine Coffee', automated=1),
            row(4, 'anna', 'Bridge Kitchen', 3, review_id=6),
            row(5, 'taylor', 'Grove Supply', clicked=1, suppressed=True),
            row(6, 'alex', 'River Café', replied=True, tracked=False, links=[], channel='amanda',
                campaign_id='ws-' + 'b' * 32, variant='C'),
            row(7, 'chris', 'Cloud Culinary', clicked=1),
        ])


def exercise(browser, width, device, args, template):
    server = Fixture(args.dist.resolve())
    server.template = template
    context = browser.new_context(**device, service_workers='block')
    context.route('**/*', server.intercept)
    context.route_web_socket('**/*', lambda sock: sock.close())
    page = context.new_page()
    page.set_default_timeout(6500)
    page.on('pageerror', lambda exc: server.violations.append(str(exc)[:120]))
    page.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    modal = page.locator('.engagement')

    def button(label):
        return page.get_by_role('button', name=label, exact=True)

    def snap(name):
        assert not server.violations, server.violations
        assert modal.evaluate("""el => {
            const box = el.getBoundingClientRect()
            return box.left >= 0 && box.right <= innerWidth + 1 &&
                el.scrollWidth <= el.clientWidth + 1 && document.body.scrollWidth <= innerWidth + 1
        }"""), (width, name, 'overflow')
        page.screenshot(path=args.screenshots / f'{name}-{width}.png', animations='disabled', scale='css')

    try:
        page.goto(design['linked'])
        entry = button('谁打开 / 谁点击')
        expect(entry).to_be_enabled()
        assert server.reads == 0
        entry.click()
        expect(modal).to_contain_text('全部客户 · 6 人 · 7 封')
        expect(modal.locator('a, img')).to_have_count(0)
        expect(modal).to_contain_text('打开信号 2 次')
        expect(modal).to_contain_text('停止跟进')
        expect(modal).to_contain_text('未跟踪打开和点击')
        snap('all')
        button('点击过链接 3').click()
        expect(modal.locator('article')).to_have_count(3)
        modal.locator('summary').first.click()
        expect(modal).to_contain_text('https://okwhipwholesale.com/products')
        snap('clicks')
        button('重点跟进 3').click()
        expect(modal.locator('article')).to_have_count(3)
        expect(modal).not_to_contain_text('taylor@')
        expect(modal).not_to_contain_text('cameron@')
        expect(modal).to_contain_text('alex@')
        expect(modal).to_contain_text('chris@')
        button('有自动请求 1').click()
        expect(modal.locator('article')).to_have_count(1)
        expect(modal).to_contain_text('drew@')
        button('有打开信号 2').click()
        expect(modal.locator('article')).to_have_count(3)
        modal.locator('input').fill('BRIDGE')
        expect(modal).to_contain_text('有打开信号 · 1 人 · 2 封')
        modal.get_by_label('按发送名单筛选').select_option(label='名单 #6')
        expect(modal).to_contain_text('有打开信号 · 1 人 · 1 封')
        expect(modal).to_contain_text('打开信号 3 次')
        button('刷新记录').click()
        expect(button('刷新记录')).to_be_enabled()
        assert server.reads == 2
        button('清空筛选').click()
        expect(modal).to_contain_text('全部客户 · 6 人 · 7 封')
        button('A/B 对比').click()
        expect(modal).not_to_contain_text('ws-' + 'a' * 32)
        expect(modal.locator('.variant')).to_have_count(2)
        expect(modal.locator('.variant').first).to_contain_text('已受理 2 人')
        expect(modal.locator('.variant').first).to_contain_text('100% · 2/2 人')
        expect(modal.locator('.variant').first).to_contain_text('50% · 1/2 人')
        expect(modal.locator('.variant').last).to_contain_text('66.7% · 2/3 人')
        snap('compare')
        modal.locator('select').select_option(value='ws-' + 'b' * 32)
        expect(modal).to_contain_text('当前只有一个版本有记录')
        expect(modal.locator('.variant')).to_contain_text('未跟踪')
        modal.locator('select').select_option(value='ws-' + 'a' * 32)
        button('查看 A 版客户').click()
        expect(modal).not_to_contain_text('ws-' + 'a' * 32)
        expect(modal).to_contain_text('全部客户 · 2 人 · 3 封')
        button('清空筛选').click()
        button('动态分组').click()
        expect(modal).to_contain_text('重点跟进 · 3 人')
        expect(modal).not_to_contain_text('taylor@')
        expect(modal).not_to_contain_text('cameron@')
        modal.locator('.selection .n-checkbox').click()
        expect(modal).to_contain_text('已选 3')
        button('停止跟进 1').click()
        expect(modal.locator('.n-checkbox')).to_have_count(0)
        expect(modal).to_contain_text('taylor@')
        button('多次打开 1').click()
        expect(modal).to_contain_text('anna@')
        button('重点跟进 3').click()
        expect(modal).to_contain_text('已选 0')
        modal.locator('.selection .n-checkbox').click()
        modal.locator('.n-checkbox', has_text='alex@').click()
        expect(modal).to_contain_text('已选 2')
        modal.locator('.selection').scroll_into_view_if_needed()
        snap('dynamic')
        modal.get_by_role('button', name='客户分组', exact=True).click()
        manager = page.locator('.group-manager')
        manager.locator('.groups button', has_text='待跟进').click()
        manager.get_by_text('加入此组（2）', exact=True).click()
        expect(manager).to_contain_text('anna@')
        expect(manager).to_contain_text('chris@')
        expect(manager).not_to_contain_text('alex@')
        expect(manager).not_to_contain_text('taylor@')
        manager.get_by_text('取消', exact=True).click()
        assert server.group_writes == 0
        manager.get_by_text('加入此组（2）', exact=True).click()
        page.screenshot(path=args.screenshots / f'confirm-group-{width}.png', animations='disabled', scale='css')
        manager.get_by_text('确认加入分组', exact=True).click()
        expect(manager).to_contain_text('分组已更新')
        assert server.group_writes == 1
        page.keyboard.press('Escape')
        expect(manager).to_be_hidden()
        expect(modal).to_be_visible()
        page.keyboard.press('Escape')
        expect(modal).to_be_hidden()
        assert not server.writes and not server.media_requests

        lines = ['Email,Contact,Company', 'p0@example.invalid,Alice,Bridge',
                 'p1@example.invalid,,Lake', 'p2@example.invalid,,']
        sheet = page.locator('.sheet-picker:visible')
        sheet.locator('input[type=file]').set_input_files(
            dict(name='example.csv', mimeType='text/csv', buffer='\n'.join(lines).encode()))
        button('使用这份模板').click()
        button('保存草稿').click()
        expect(page.locator('.compose-draft:visible')).to_contain_text('草稿已保存')
        button('全选本次导入（3）').click()
        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 3 人', exact=True)).to_be_visible()
        button('下一封').click()
        page.locator('.personal-copy input').fill('Lake only')
        tracking = page.locator('.n-checkbox', has_text='记录打开和点击')
        review = page.locator('.n-checkbox', has_text='我已核对本批')
        expect(tracking).to_have_attribute('aria-checked', 'false')
        review.click()
        tracking.click()
        expect(review).to_have_attribute('aria-checked', 'false')
        review.click()
        button('预览并审核邮件').click()
        expect(page.get_by_text('本批启用打开记录', exact=False)).to_be_visible()
        expect(page.locator('.review-links')).to_contain_text('不记录点击 · Watch the video')
        expect(page.locator('.review-links')).to_contain_text('记录点击 · Contact on WhatsApp')
        page.locator('.review-links').scroll_into_view_if_needed()
        page.screenshot(path=args.screenshots / f'preview-{width}.png', animations='disabled', scale='css')
        expect(button('审核通过，进入发送确认')).to_be_disabled()
        assert not server.violations and not server.media_requests, server.violations
        print(width, 'OK: report, dynamic groups, A/B drilldown, synthetic group confirmation, opt-in, preview only')
    except Exception:
        print(server.violations, page.locator('body').inner_text()[-1000:])
        raise
    finally:
        context.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Assertions required')
    parser = argparse.ArgumentParser()
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', required=True, type=Path)
    args = parser.parse_args()
    args.screenshots.mkdir(parents=True, exist_ok=True)
    template = design['saved_template']()
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        try:
            for width, name in [(1280, None), (768, 'iPad Mini'), (375, 'iPhone X')]:
                device = dict(pw.devices[name]) if name else {}
                device['viewport'] = dict(width=width, height=970 if width > 400 else 812)
                exercise(browser, width, device, args, template)
        finally:
            browser.close()
