"""Offline schedule smoke test. Every API is intercepted and delivery is forbidden."""
import argparse
import time
from datetime import datetime, timedelta, timezone
from pathlib import Path
from runpy import run_path
from zoneinfo import ZoneInfo

from playwright.sync_api import expect, sync_playwright

fixture = run_path(str(Path(__file__).with_name('mail-drafts-browser.py')))


class Schedule(fixture['Drafts']):
    def __init__(self, root):
        super().__init__(root)
        self.jobs = []
        self.ops = []
        self.previous = self.now - 3600
        self.preview = None
        self.when = (datetime.now(timezone.utc) + timedelta(days=2)).replace(
            hour=16, minute=30, second=0, microsecond=0)
        self.proof = str(int(time.time()) + 600) + '.' + 'c' * 64

    def mail(self, action, inp):
        if action == 'batch_draft' and inp['action'] == 'save':
            return self.batch_result(inp)
        if action == 'batch_draft' and inp['action'] == 'get':
            data = super().mail(action, inp)
            data['last_sent_at'] = [self.previous, 0]
            return data
        if action == 'status':
            data = super().mail(action, inp)
            data.update(enabled=False, block_reason='今日额度不足', remaining=0)
            return data
        if action == 'preview':
            assert inp['send_at'] == int(self.when.timestamp())
            assert inp['batch_reviewed'] and inp['recipients'] == self.saved[0][:1]
            assert inp['personalized'][0]['subject'] == 'My note for Alex'
            self.preview = inp
            data = self.mail('status', dict(review_id=0))
            data.update(enabled=True, block_reason='', remaining=50, footer='Unsubscribe',
                        expires_at=int(self.proof[:10]), fingerprint=self.proof,
                        last_sent_at=[self.previous], receipts=[dict(recipient=self.saved[0][0],
                        state='accepted', sent_at=self.previous, reference='ws-' + 'a' * 32)])
            data.update(inp)
            return data
        if action == 'schedule':
            op = inp['action']
            self.ops.append(op)
            if op == 'create':
                assert not self.jobs and self.preview
                assert inp == dict(action='create', draft=self.preview, fingerprint=self.proof, confirmed=True)
                self.jobs.append(dict(id=2, send_at=self.preview['send_at'], total=1, accepted=0,
                                      subject='Catalog', state='pending', reason=''))
            elif op == 'cancel':
                assert inp == dict(action='cancel', id=2) and self.jobs[0]['state'] == 'pending'
                self.jobs[0]['state'] = 'cancelled'
            else:
                assert inp == dict(action='list')
            return dict(items=self.jobs, id=2 if op != 'list' else 0)
        return super().mail(action, inp)


def exercise(browser, root, width, folder, device):
    server = Schedule(root)
    context = browser.new_context(**{**device, 'viewport': dict(width=width, height=960)},
                                  service_workers='block', timezone_id='Europe/London')
    context.route('**/*', server.intercept)
    if hasattr(context, 'route_web_socket'):
        def deny(sock):
            server.violations.append('WebSocket')
            sock.close()
        context.route_web_socket('**/*', deny)
    page = context.new_page()
    page.set_default_timeout(6000)
    page.on('pageerror', lambda error: server.violations.append(str(error)[:130]))
    page.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")

    def button(label):
        return page.get_by_role('button', name=label, exact=True)

    def snap(name):
        assert page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth + 1 &&
            [...document.querySelectorAll('.schedules,.timing,.time-lines,.schedule-options')]
                .every(el=>el.scrollWidth<=el.clientWidth+1)"""), name
        if folder:
            page.screenshot(path=folder / f'{name}-{width}.png', animations='disabled', scale='css')

    try:
        page.goto(fixture['DRAFTS'])
        button('继续编辑名单 #1').click()
        expect(page.get_by_label('立即发送', exact=True)).to_be_checked()
        expect(page.locator('.addresses .sent-mark')).to_contain_text('已发过')
        expect(page.locator('.addresses .sent-mark')).to_have_count(1)
        page.get_by_label('定时发送', exact=True).check()
        expect(button('预览并审核邮件')).to_be_disabled()
        zone = 'America/New_York'
        local = server.when.astimezone(ZoneInfo(zone))
        bj = server.when.astimezone(ZoneInfo('Asia/Shanghai'))
        page.get_by_label('发送时区', exact=True).select_option(zone)
        page.get_by_label('发送日期', exact=True).fill(local.strftime('%Y-%m-%d'))
        page.get_by_label('发送时刻', exact=True).fill(local.strftime('%H:%M'))
        for x in [local, bj]:
            expect(page.locator('.timing')).to_contain_text(x.strftime('%Y-%m-%d'))
            expect(page.locator('.timing')).to_contain_text(x.strftime('%H:%M'))
        snap('select')
        page.get_by_text('我已核对本批', exact=False).click()
        button('预览并审核邮件').click()
        expect(page.locator('.personal-review')).to_contain_text('My note for Alex')
        expect(page.locator('.personal-review .sent-mark')).to_contain_text('已发过')
        expect(page.locator('.repeat-note')).to_contain_text('本次将再次发送给 1 位客户')
        expect(page.locator('.time-lines')).to_contain_text(bj.strftime('%H:%M'))
        expect(button('审核通过，进入发送确认')).to_be_disabled()
        page.get_by_text('我已核对最终收件名单', exact=False).click()
        button('审核通过，进入发送确认').click()
        expect(button('确认用 Amanda 发送 1 封')).to_have_count(0)
        assert not server.ops
        button('确认定时发送 1 封').scroll_into_view_if_needed()
        snap('confirm')
        button('确认定时发送 1 封').click()
        expect(page.locator('.schedules')).to_contain_text('等待发送')
        assert server.ops == ['create']
        page.goto(fixture['MARKET'])
        button('定时发送记录').click()
        expect(page.locator('.schedules')).to_contain_text('等待发送')
        button('刷新记录').click()
        button('取消定时').click()
        snap('cancel')
        button('保留定时').click()
        assert server.ops == ['create', 'list', 'list']
        button('取消定时').click()
        button('确认取消定时').click()
        expect(page.locator('.schedules article')).to_contain_text('已取消')
        expect(button('取消定时')).to_have_count(0)
        assert server.ops == ['create', 'list', 'list', 'cancel']
        assert not server.violations, server.violations
        snap('cancelled')
        print(width, 'passed: selected zone, tomorrow quota, signed approval, reopen, cancel, no dispatch')
    finally:
        if server.violations:
            print(server.violations)
        context.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Run without -O: assertions are required')
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', type=Path)
    parser.add_argument('--engine', choices=['webkit', 'chromium'], default='chromium')
    args = parser.parse_args()
    if args.screenshots:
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
