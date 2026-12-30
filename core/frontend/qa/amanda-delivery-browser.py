"""Offline-only. Every request must hit this fixture, with no dispatch endpoint."""
import argparse
import hashlib
from pathlib import Path
from runpy import run_path

from playwright.sync_api import expect, sync_playwright

base = run_path(str(Path(__file__).with_name('mail-quick-browser.py')))
origin = base['ORIGIN']
reason_counts = {'ali_frequency': 21, 'ali_spam': 5, 'invalid_address': 5,
                 'invalid_domain': 1, 'needs_review': 1}


class Fixture(base['Fixture']):
    interval = 60
    paused = True

    def __init__(self, dist):
        super().__init__(dist)
        self.changes = []
        reasons = [key for key, n in reason_counts.items() for _ in range(n)]
        self.rows = []
        for number in range(95):
            row = dict(reference='ws-' + str(number).zfill(32),
                       recipient=f'test{number}@example.invalid', company='Test Company',
                       subject='Product catalog', sent_at=1797901200 + 5 * number,
                       review_id=4 if number < 50 else 5, tracked=False, opens=0,
                       last_open=0, automated=0, replied=False, suppressed=False, links=[])
            if number < len(reasons):
                row.update(bounce_reason=reasons[number], bounced_at=1797907200)
            self.rows.append(row)
        self.members[1] = [row['recipient'] for row in self.rows]
        self.groups[1]['count'] = len(self.members[1])
        self.saved = [self.members[1][:26]]
        self.batches[(1,)] = dict(version=1, updated_at=self.now,
            draft=dict(subject='Catalog', body='Here is your catalog.', individual=True,
                       recipients=self.saved[0], copies=[dict(recipient=email, subject=f'Catalog {i}',
                       body=f'Hello {i}, here is the catalog.') for i,email in enumerate(self.saved[0])]))

    def intercept(self, route):
        if route.request.method == 'GET' and route.request.url in (
                origin + '/market?mode=amanda', origin + '/market?mode=amanda&draft=1', origin + '/mail-replies'):
            raw = (self.root / 'index.html').read_bytes().replace(
                b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
            return route.fulfill(body=raw, content_type='text/html; charset=utf-8')
        return super().intercept(route)

    def mail(self, action, inp):
        if action == 'status':
            assert inp in [dict(review_id=0), dict(review_id=1, review_ids=[1])]
            return dict(super().mail(action, dict(review_id=0)), interval_seconds=self.interval, next_send_at=0,
                        pause_version=17 if self.paused else 0, batch_paused=self.paused, bounce_24h=7,
                        pause_reason='阿里邮箱限制了发送频率。' if self.paused else '')
        if action == 'batch_draft' and inp['action'] == 'get':
            data = self.batch_result(inp)
            data['last_sent_at'] = [row['sent_at'] for row in self.rows[:26]]
            data['profiles'] = [dict(email=email, contact=f'Contact {i}', company=f'Company {i}')
                                for i,email in enumerate(self.saved[0])]
            return data
        if action == 'limit':
            assert inp in [dict(interval_seconds=120, confirmed=True),
                           dict(resume=True, pause_version=17, confirmed=True)]
            self.changes.append(inp)
            if inp.get('resume'):
                self.paused = False
            else:
                self.interval = inp['interval_seconds']
            return True
        if action == 'engagement':
            assert not inp
            earlier = dict(self.rows[-1], reference='ws-' + 'a'*32, sent_at=1797701200,
                           tracked=True, opens=2, last_open=1797701900, replied=True, replies=2,
                           replied_at=1797702900, links=[dict(label='Catalog',
                           url='https://okwhipwholesale.com/specs', clicks=1, last_click=1797701733)])
            return dict(enabled=True, rows=[earlier, *self.rows], truncated=False)
        if action == 'send_index':
            assert not inp
            salt = 'e' * 32
            rows = [dict(key=hashlib.sha256((salt + ':' + row['recipient']).encode()).hexdigest(),
                         sent_at=row['sent_at'], pending=False, bounce_reason=row.get('bounce_reason',''),
                         hard_bounce=row.get('bounce_reason','').startswith('invalid_')) for row in self.rows]
            return dict(salt=salt, rows=rows, companies=[])
        if action == 'threads' and inp.get('view') == 'feedback':
            assert inp == dict(sync=False, view='feedback')
            response = super().mail('threads', dict(sync=False))
            response['threads'][0].update(feedback='policy_rejection', bounce_reason='ali_frequency')
            response['threads'][1].update(feedback='hard_bounce', bounce_reason='invalid_domain')
            return response
        return super().mail(action, inp)


def exercise(browser, width, height, folder, dist):
    server = Fixture(dist)
    context = browser.new_context(viewport={'width':width,'height':height}, service_workers='block')
    context.route('**/*', server.intercept)
    context.route_web_socket('**/*', lambda socket: socket.close())
    page = context.new_page()
    page.set_default_timeout(7000)
    page.on('pageerror', lambda exc: server.violations.append(str(exc)[:150]))
    page.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")

    def button(label):
        return page.get_by_role('button', name=label, exact=True)

    def snap(name, panel):
        assert not server.violations, server.violations
        assert panel.evaluate("""el => {
            const box = el.getBoundingClientRect()
            return box.left >= 0 && box.right <= innerWidth + 1 &&
              el.scrollWidth <= el.clientWidth + 1 && document.body.scrollWidth <= innerWidth + 1
        }"""), (name, width, 'overflow')
        page.screenshot(path=folder / f'{name}-{width}.png', animations='disabled', scale='css')

    try:
        page.goto(origin + '/market?mode=amanda')
        expect(page.locator('.pace')).to_contain_text('批量发送已暂停')
        expect(page.locator('.pace')).to_contain_text('近 24 小时有 7 封普通退信')
        expect(page.locator('.bounce-notice[role=status]')).to_contain_text('记录回执后按原间隔继续下一封')
        page.locator('.pace').scroll_into_view_if_needed()
        snap('paused', page.locator('.pace'))
        button('退信明细').click()
        modal = page.locator('.engagement')
        expect(modal).to_contain_text('已受理 96 封，其中退信 33 封，未见退信 63 封')
        modal.get_by_label('按受理日期筛选').select_option(index=1)
        expect(modal).to_contain_text('已受理 95 封，其中退信 33 封，未见退信 62 封')
        expect(modal).to_contain_text('已退信 · 全部客户 · 33 人 · 33 封')
        for name, count in [('阿里限制发信频率',21),('阿里反垃圾拦截',5),('邮箱不存在',5),
                            ('邮箱域名不存在',1),('退信原因待核实',1)]:
            button(f'{name} {count} 封').click()
            expect(modal.locator('article')).to_have_count(min(20,count))
            expect(modal.locator('article').first).to_contain_text('已退信 · ' + name)
            expect(modal.locator('article').first).to_contain_text('未跟踪打开和点击')
            if count == 21:
                snap('bounces',modal)
                button('显示更多').click()
                expect(modal.locator('article')).to_have_count(21)
        modal.get_by_label('按发送名单筛选').select_option(label='名单 #5')
        expect(modal).to_contain_text('已受理 45 封，其中退信 0 封，未见退信 45 封')
        button('清空筛选').click()
        button('点击过链接 1').click()
        expect(modal.locator('article')).to_have_count(1)
        expect(modal).to_contain_text('已回复 2 封')
        expect(modal).to_contain_text('打开信号 2 次')
        modal.locator('summary').first.click()
        expect(modal).to_contain_text('https://okwhipwholesale.com/specs')
        expect(modal.locator('a,img')).to_have_count(0)
        page.keyboard.press('Escape')
        expect(modal).to_be_hidden()
        button('发送记录').click()
        expect(modal).to_contain_text('全部客户 · 95 人 · 96 封')
        page.keyboard.press('Escape')
        expect(modal).to_be_hidden()
        button('设置发送间隔').click()
        interval = page.get_by_label('发送间隔秒数')
        for value in ['60', '601', '9', '10.5']:
            interval.fill(value)
            expect(button('保存发送间隔')).to_be_disabled()
        interval.fill('120')
        snap('interval',page.locator('.pace-dialog'))
        button('保存发送间隔').click()
        expect(page.locator('.pace')).to_contain_text('至少 120 秒')
        expect(page.locator('.pause')).to_be_visible()
        assert len(server.changes) == 1
        button('解除暂停').click()
        expect(button('确认解除暂停')).to_be_disabled()
        button('取消').click()
        expect(page.locator('.pace-dialog')).to_be_hidden()
        assert len(server.changes) == 1
        button('解除暂停').click()
        page.locator('.pace-dialog .n-checkbox').click()
        button('确认解除暂停').click()
        expect(page.locator('.pause')).to_be_hidden()
        expect(page.locator('.pace')).to_contain_text('近 24 小时有 7 封普通退信，仅作提醒')
        expect(page.locator('.pace')).not_to_contain_text('批量发送已暂停')
        expect(button('解除暂停')).to_have_count(0)
        expect(page.locator('.amanda')).to_contain_text('本次暂停已解除')
        assert len(server.changes) == 2 and server.interval == 120
        page.locator('.quick-groups:visible').get_by_text('展会客户',exact=True).click()
        manager = page.locator('.group-manager')
        expect(manager).to_contain_text('阿里限制发信频率')
        manager.locator('.group-history select').select_option('invalid')
        expect(manager.locator('.members .n-checkbox')).to_have_count(6)
        manager.locator('.group-history select').select_option('')
        manager.get_by_text('全选当前结果（95）', exact=True).click()
        manager.get_by_text('使用所选邮箱（95）', exact=True).click()
        sheet = page.locator('.sheet-picker:visible')
        expect(sheet).to_contain_text('全部退信 33')
        expect(sheet).to_contain_text('邮箱或域名无效 6')
        button('阿里限制 26').click()
        expect(sheet).to_contain_text('26 条结果')
        expect(sheet).to_contain_text('阿里限制发信频率')
        button('其他退信待核实 1').click()
        expect(sheet.locator('.sheet-row')).to_have_count(1)
        expect(sheet.locator('.sheet-row')).to_contain_text('退信原因待核实')
        sheet.locator('.history-check').scroll_into_view_if_needed()
        snap('sheet',sheet)
        page.goto(origin + '/mail-replies')
        button('退信与退订').click()
        expect(page.locator('.thread-list')).to_contain_text('阿里限制发信频率')
        expect(page.locator('.thread-list')).to_contain_text('邮箱域名不存在')
        server.paused = True
        page.goto(origin + '/market?mode=amanda&draft=1')
        labels = page.locator('.addresses .sent-mark')
        checked = page.locator('.addresses [role=checkbox][aria-checked=true]')
        expect(checked).to_have_count(26)
        expect(labels.filter(has_text='阿里限制发信频率')).to_have_count(21)
        expect(labels.filter(has_text='阿里反垃圾拦截')).to_have_count(5)
        expect(page.locator('.addresses')).to_contain_text('Contact 0 · Company 0')
        expect(page.get_by_label('立即发送', exact=True)).to_be_checked()
        retries = page.locator('.retry-options')
        retries.scroll_into_view_if_needed()
        assert checked.evaluate_all("""rows => rows.every((x,i) => i === 0 ||
            rows[i-1].getBoundingClientRect().bottom <= x.getBoundingClientRect().top + 1)""")
        snap('retry', retries)
        button('只选限频 21 人').click()
        expect(checked).to_have_count(21)
        expect(checked.filter(has_text='阿里反垃圾拦截')).to_have_count(0)
        with page.expect_response(lambda r: r.url == origin + base['BASE'] + 'batch_draft'):
            button('只选反垃圾拦截 5 人').click()
        expect(checked).to_have_count(5)
        expect(checked.filter(has_text='阿里限制发信频率')).to_have_count(0)
        saved = server.batches[(1,)]['draft']
        assert saved['recipients'] == server.saved[0][21:] and len(saved['copies']) == 26
        expect(page.get_by_label('立即发送', exact=True)).to_be_checked()
        expect(button('预览并审核邮件')).to_be_disabled()
        assert len(server.changes) == 2 and server.paused
        server.rows[0].pop('bounce_reason')
        button('刷新额度和回执').click()
        expect(button('只选限频 20 人')).to_be_visible()
        expect(checked).to_have_count(5)
        checked.first.click()
        expect(checked).to_have_count(4)
        assert not server.violations, server.violations
        print(f'{width}x{height}: 95/33/62, filters, signals, limits, resume, group, sheet, feedback OK')
    except Exception:
        print(server.violations, page.locator('body').inner_text()[-700:])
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
    args.screenshots.mkdir(parents=True,exist_ok=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        try:
            for width, height in [(375,812), (768,1024), (844,390), (1280,900)]:
                exercise(browser,width,height,args.screenshots,args.dist.resolve())
        finally:
            browser.close()
