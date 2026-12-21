"""Offline draft navigation tests. Synthetic in-memory fixture, no live endpoints."""
import argparse
from copy import deepcopy
from pathlib import Path
from runpy import run_path
from urllib.parse import unquote

from playwright.sync_api import expect, sync_playwright

profiles = run_path(str(Path(__file__).with_name('mail-profiles-browser.py')))
quick = profiles['quick']
ORIGIN = quick['ORIGIN']
DRAFTS = ORIGIN + '/mail-drafts'
MARKET = ORIGIN + '/market?mode=amanda'
SUBJECT = 'Kitchen catalog request'
BODY = 'Dear {{contact}},\n\nPlease find the catalog.'
LIST_SUBJECT = 'Samples for {{company}}'
LIST_BODY = 'Dear {{contact}},\n\nWhich sample would you like?'


class Drafts(profiles['Profiles']):
    def __init__(self, dist):
        super().__init__(dist, profiles['PEOPLE'][:2])
        self.complete = True
        self.list_reads = 0
        self.allow_edit = False
        self.expired = False
        self.restore_attempts = 0
        self.drafts['amanda'].update(subject=SUBJECT, body=BODY, version=2, updated_at=self.now)
        # Only the first of two eligible people was selected. Preserve this subset
        # and a hand-edited copy that differs from the common draft and template.
        self.saved = [[person['email'] for person in self.people]]
        person = self.people[0]
        chosen = dict(recipient=person['email'], subject='My note for Alex',
                      body='Dear Alex Bell,\n\nOne sample is ready.')
        self.batches[(1,)] = dict(
            version=3, updated_at=self.now - 90,
            draft=dict(subject=LIST_SUBJECT, body=LIST_BODY, individual=True,
                       recipients=[person['email']], copies=[chosen]))

    def mail(self, action, inp):
        if action == 'batch_draft':
            assert inp in ({'action': 'list'}, {'action': 'get', 'review_ids': [1]})
            self.list_reads += int(inp['action'] == 'list')
        elif action == 'compose_draft':
            if inp['action'] != 'get':
                assert self.allow_edit and inp['action'] == 'save' and inp['channel'] == 'amanda'
                assert inp['subject'] == 'Saved just before leaving' and inp['body'] == BODY
                assert not self.writes
        elif action == 'groups':
            assert inp in ({'action': 'shortcuts'}, {'action': 'list'})
        else:
            assert action in ('status', 'inbox', 'send_index')
        return super().mail(action, inp)

    def intercept(self, route):
        request = route.request
        if self.expired and request.url in (ORIGIN + quick['BASE'] + 'status',
                                             ORIGIN + '/api/okwhip/auth/workspace/restore'):
            restore = request.url.endswith('/restore')
            if request.method != 'POST' or request.post_data_json != ({} if restore else {'review_id': 0}):
                self.violations.append('unexpected session request')
                return route.abort()
            self.restore_attempts += int(restore)
            return route.fulfill(status=401, json=dict(code=401, success=False))
        if request.url in (DRAFTS, MARKET) and request.method == 'GET':
            raw = (self.root / 'index.html').read_bytes().replace(
                b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
            return route.fulfill(body=raw, content_type='text/html')
        # Bypass Profiles' manual submission handler. Even reopening an existing
        # list must never create a review, modify a draft or attempt delivery.
        return quick['Fixture'].intercept(self, route)


def exercise(browser, root, width, folder, device):
    server = Drafts(root)
    original = deepcopy((server.drafts, server.batches, server.saved))
    context = browser.new_context(**{**device, 'viewport': dict(width=width, height=960)},
                                  service_workers='block')
    context.route('**/*', server.intercept)

    def deny(sock):
        server.violations.append('WebSocket')
        sock.close()

    if hasattr(context, 'route_web_socket'):
        context.route_web_socket('**/*', deny)
    page = context.new_page()
    page.set_default_timeout(8500)
    page.on('pageerror', lambda exc: server.violations.append(str(exc)[:120]))
    page.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    drafts = page.locator('main.mail-drafts')
    header = page.locator('.compose-actions').get_by_role('button', name='草稿箱', exact=True)
    sidebar = page.locator('.nav-section a[href="/mail-drafts"]:visible')
    title = page.get_by_label('Amanda 邮件主题', exact=True)
    body = page.get_by_label('Amanda 纯文本正文', exact=True)
    resume = drafts.get_by_role('button', name='继续编辑', exact=True)
    batch = drafts.get_by_role('button', name='继续编辑名单 #1', exact=True)

    def snap(name):
        assert page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth + 1 &&
            Array.from(document.querySelectorAll('main.mail-drafts, .letter-editor, .personal-copy'))
                .every(el=>el.scrollWidth<=el.clientWidth+1)"""), name
        assert not any(s in unquote(page.url) for s in
                       (SUBJECT, LIST_SUBJECT, 'example.invalid', 'Alex Bell', 'synthetic-fixture'))
        if folder:
            page.screenshot(path=folder / f'{name}-{width}.png', animations='disabled', scale='css')

    def assert_unchanged():
        assert not server.writes and not server.violations, server.violations
        assert (server.drafts, server.batches, server.saved) == original

    def expect_box():
        expect(page).to_have_url(DRAFTS)
        expect(drafts.locator('.common-draft')).to_contain_text('共用草稿')
        expect(drafts).to_contain_text(SUBJECT)
        expect(resume).to_be_enabled()
        expect(batch).to_be_enabled()

    try:
        page.goto(MARKET)
        expect(title).to_have_value(SUBJECT)
        expect(header).to_be_in_viewport()
        expect(sidebar).to_be_visible()
        expect(header).to_be_enabled()
        snap('entry')
        header.click()
        expect_box()
        snap('drafts')
        resume.click()
        expect(title).to_have_value(SUBJECT)
        expect(page.locator('.sheet-picker:visible')).to_have_count(1)
        expect(body).to_have_value(BODY.replace('{{contact}}', '【联系人】'))
        expect(title).to_be_in_viewport()
        expect(page.locator('.recipient-counts')).to_contain_text('已选 0 个')
        snap('common')
        page.go_back()
        expect_box()
        previous = server.list_reads
        batch.click()
        expect(page.locator('.amanda')).to_contain_text('已恢复名单 #1')
        expect(title).to_have_value(LIST_SUBJECT.replace('{{company}}', '【公司】'))
        expect(body).to_have_value(LIST_BODY.replace('{{contact}}', '【联系人】'))
        expect(page.get_by_text('本次已选 1 人', exact=True)).to_be_visible()
        expect(page.locator('.addresses .n-checkbox')).to_have_count(2)
        expect(page.locator('.personal-copy input')).to_have_value('My note for Alex')
        expect(page.locator('.personal-copy textarea')).to_have_value(
            'Dear Alex Bell,\n\nOne sample is ready.')
        expect(page.get_by_role('button', name='预览并审核邮件', exact=True)).to_be_disabled()
        snap('batch')
        assert server.batch_reads == [(1,)] and server.list_reads > previous
        assert_unchanged()
        # Simulate a different workspace with a common letter but no saved recipient list.
        server.batches.clear()
        server.saved.clear()
        original = deepcopy((server.drafts, server.batches, server.saved))
        sidebar.click()
        expect(page).to_have_url(DRAFTS)
        expect(drafts.locator('.list-drafts')).to_contain_text('还没有名单草稿')
        expect(drafts).to_contain_text(SUBJECT)
        expect(batch).to_have_count(0)
        expect(resume).to_be_enabled()
        snap('no-list')
        assert_unchanged()
        # Navigate before the common auto-save debounce fires. Only this explicit
        # fixture edit may cause a write and it must complete before the list loads.
        server.allow_edit = True
        resume.click()
        expect(title).to_have_value(SUBJECT)
        title.fill('Saved just before leaving')
        header.click()
        expect(drafts.locator('.common-draft')).to_contain_text('Saved just before leaving')
        assert len(server.writes) == 1 and not server.violations
        server.allow_edit = False
        # A stale session on the deep link must not reveal the previously read drafts.
        reads = (len(server.gets), server.list_reads, len(server.batch_reads))
        server.expired = True
        page.reload()
        expect(page.get_by_role('button', name='重新登录')).to_be_visible()
        expect(page.locator('body')).not_to_contain_text(SUBJECT)
        expect(resume).to_have_count(0)
        assert server.restore_attempts == 1
        assert reads == (len(server.gets), server.list_reads, len(server.batch_reads))
        expect(page.locator('body')).not_to_contain_text('Saved just before leaving')
        assert len(server.writes) == 1 and not server.violations
        print(width, 'passed: both entries, common, back, saved subset, personal copies, immediate save, expired, no dispatch')
    finally:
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
