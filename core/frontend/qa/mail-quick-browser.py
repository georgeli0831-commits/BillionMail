"""Offline Playwright smoke test of both mail views using synthetic data."""
import argparse
from pathlib import Path
import time
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


ORIGIN = 'http://127.0.0.1:4360'
BATCH = '/api/okwhip/v1/sourcing/batches/mail_'
BASE = BATCH + 'amanda_'
NAMES = ['展会客户', '官网询盘', 'Facebook', '待跟进', '已报价', '寄样中', '已成交', '老客户']
BUYER = 'buyer@example.invalid'
BUYER2 = 'warehouse@example.invalid'
RECIPIENT = 'private-recipient@example.invalid'
SUBJECT = 'Product information request'
BODY = 'Thanks for your interest.\nWhat package size would you like?'
RENAME = '网站询盘'


class Fixture:
    """One server per viewport, shared by reloads and both routes."""

    def __init__(self, root):
        self.root = root
        self.now = int(time.time())
        self.violations = []
        self.groups = {i: dict(id=i, name=name, count=0, version=1)
                       for i, name in enumerate(NAMES, 1)}
        self.members = {1: [BUYER, BUYER2], 2: [BUYER]}
        for i, members in self.members.items():
            self.groups[i]['count'] = len(members)
        self.pins = list(self.groups)
        self.pin_version = 1
        self.drafts = {
            channel: dict(channel=channel, version=0, subject='', body='', body_mode=mode,
                          template_id=0, name='', include_logo=False, updated_at=0)
            for channel, mode in [('single', 'template'), ('amanda', 'plain')]}
        self.gets = []
        self.writes = []
        self.saved = []
        self.batches = {}
        self.batch_reads = []

    def group_result(self, inp):
        op = inp['action']
        group_id = inp.get('group_id', 0)
        if op in ('list', 'shortcuts'):
            assert inp == {'action': op}
        elif op == 'members':
            assert group_id in self.groups and inp == dict(action='members', group_id=group_id)
        elif op == 'set_pins':
            ids = inp['pin_ids']
            assert inp == dict(action='set_pins', pin_ids=ids, pin_version=self.pin_version,
                               confirmed=True)
            assert len(set(ids)) == len(ids) <= 8 and set(ids) <= set(self.groups)
            self.pins = ids
            self.pin_version += 1
        elif op == 'rename':
            assert inp == dict(action='rename', group_id=2, version=1, name=RENAME, confirmed=True)
            assert self.groups[2]['version'] == 1
            self.groups[2].update(name=RENAME, version=2)
        else:
            raise AssertionError('unexpected group action ' + op)
        return dict(groups=list(reversed(self.groups.values())), group_id=group_id,
                    recipients=self.members.get(group_id, []), pin_ids=self.pins,
                    pin_version=self.pin_version)

    def draft_result(self, inp):
        channel = inp['channel']
        current = self.drafts[channel]
        if inp['action'] == 'get':
            assert inp == dict(action='get', channel=channel)
            self.gets.append(channel)
        else:
            assert inp['action'] == 'save' and inp['version'] == current['version']
            assert set(inp) == (set(current) - {'updated_at'}) | {'action'}
            assert RECIPIENT not in str(inp) and BUYER not in str(inp) and BUYER2 not in str(inp)
            self.writes.append(inp)
            current.update({key: inp[key] for key in current if key != 'updated_at'})
            current.update(version=current['version'] + 1, updated_at=int(time.time()))
        return current

    def batch_result(self, inp):
        # No mark/dispatch operations are accepted by these offline editor tests.
        if inp == {'action': 'list'}:
            return dict(recent=[dict(review_ids=list(ids), updated_at=d['updated_at'])
                                for ids, d in self.batches.items()])
        ids = tuple(inp['review_ids'])
        assert 1 <= len(ids) <= 20 and len(set(ids)) == len(ids)
        assert all(isinstance(i, int) and 1 <= i <= len(self.saved) for i in ids)
        addresses = [email for i in ids for email in self.saved[i - 1]]
        current = self.batches.get(ids, dict(version=0, updated_at=0))
        if inp['action'] == 'get':
            assert set(inp) == {'action', 'review_ids'}
            self.batch_reads.append(ids)
            return dict(current, review_ids=list(ids), eligible=addresses)
        assert inp['action'] == 'save' and inp['version'] == current['version']
        assert set(inp) == {'action', 'review_ids', 'version', 'draft'}
        d = inp['draft']
        assert set(d) == {'recipients', 'copies', 'individual', 'subject', 'body'}
        assert all(set(item) == {'recipient', 'subject', 'body'} for item in d['copies'])
        for rows in [d['recipients'], [item['recipient'] for item in d['copies']]]:
            assert len(rows) == len(set(rows)) and set(rows) <= set(addresses)
        self.batches[ids] = dict(version=current['version'] + 1, updated_at=self.now, draft=d)
        return dict(review_ids=list(ids), version=self.batches[ids]['version'], updated_at=self.now)

    def mail(self, action, inp):
        if action == 'batch_draft':
            return self.batch_result(inp)
        if action == 'send_index':
            assert inp == {}
            return dict(salt='f'*32, rows=[], companies=[])
        if action == 'groups':
            return self.group_result(inp)
        if action == 'compose_draft':
            return self.draft_result(inp)
        if action == 'status':
            assert inp == {'review_id': 0}
            return dict(sender='amanda@okwhiptrade.com', display_name='Amanda | OK Whip',
                        reply_to='amanda@okwhiptrade.com', company='Fixture Company',
                        postal_address='Fixture Address', can_set_limit=True, custom_limit=50,
                        daily_limit=50, remaining=50, enabled=False, block_reason='演示环境仅供预览。', receipts=[])
        if action == 'preferences':
            assert inp == {'action': 'get'}
            return dict(version=0, mode='manual', presets=[], selected=0, instruction='')
        if action == 'inbox':
            assert inp == {'action': 'status'}
            return dict(revision='fixture', unread=0, last_sync=self.now,
                        sync_error=False, auto_sync=True, ai_enabled=False)
        if action == 'threads':
            assert inp == {'sync': False}
            threads = []
            for i, address in enumerate([BUYER, BUYER2], 1):
                stamp = self.now - i * 90
                threads.append(dict(id='ws-' + str(i) * 32, recipient=address, unread=0,
                                    subject='Re: Catalog request %d' % i, updated_at=stamp,
                                    can_reply=True, block_reason='', draft_state='disabled',
                                    messages=[dict(id=str(i), direction='in', state='received',
                                                   at=stamp, body='Could you share the catalog?')]))
            return dict(threads=threads, scanned=0, synced=0, daily_limit=50, remaining=50)
        raise AssertionError('unexpected API, sending forbidden: ' + action)

    def intercept(self, route):
        request = route.request
        url = urlsplit(request.url)
        path = url.path

        def ok(data):
            return route.fulfill(json=dict(code=0, success=True, data=data, msg='fixture'))

        try:
            assert url.scheme + '://' + url.netloc == ORIGIN, 'external origin'
            if path.startswith(BASE):
                assert request.method == 'POST' and not url.query
                assert request.headers.get('authorization') == 'Bearer synthetic-fixture'
                assert request.headers.get('x-okwhip-login') == '1'
                return ok(self.mail(path[len(BASE):], request.post_data_json))
            if path == BATCH + 'ab_status':
                assert request.method == 'POST' and request.post_data_json == {'id': 0}
                return ok({'enabled': False})
            if path == '/api/languages/get':
                return ok(dict(current_language='zh', available_languages=[dict(cn='简体中文', name='zh')]))
            if path == '/api/settings/get_version':
                return ok({'version': 'fixture'})
            assert request.method == 'GET'
            if path == '/api/okwhip/mail/provider/settings':
                return ok(dict(enabled=True, ready=True, https_permitted=True, delivery_enabled=False,
                               sender_identities=[dict(email='sales@example.invalid', display_name='Sales',
                                                       reply_to='sales@example.invalid', reply_confirmed=True)]))
            if path == '/api/email_template/all':
                return ok([])
            assert not path.startswith('/api/'), 'unexpected API, no task or mail endpoints allowed'
            asset = self.root / ('index.html' if path in ('/market', '/mail-replies') else path.lstrip('/'))
            assert asset.resolve().is_relative_to(self.root) and asset.is_file(), 'unknown asset'
            return route.fulfill(path=asset)
        except (AssertionError, KeyError, TypeError, ValueError) as exc:
            self.violations.append((path, str(exc)))
            return route.abort()


def exercise(browser, root, width, screenshots):
    server = Fixture(root)
    context = browser.new_context(viewport={'width': width, 'height': 920}, service_workers='block')
    context.route('**/*', server.intercept)
    if hasattr(context, 'route_web_socket'):
        def deny_socket(sock):
            server.violations.append('WebSocket')
            sock.close()
        context.route_web_socket('**/*', deny_socket)
    page = context.new_page()
    page.set_default_timeout(9000)
    page.on('pageerror', lambda exc: server.violations.append(str(exc)[:120]))
    page.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    quick = page.locator('.quick-groups:visible')
    editor = page.locator('.quick-editor')
    manager = page.locator('.group-manager')
    recipient = page.get_by_placeholder('手动输入一个测试邮箱')
    subject = page.get_by_placeholder('已有模板会带入主题，可修改')
    body = page.locator('.n-form textarea:visible').first

    def check_order(names):
        expect(quick.locator('.quick-list button span')).to_have_text(names)
        assert not server.violations, server.violations

    def snapshot(name):
        # On narrow screens only the inner strip itself may horizontally scroll.
        assert page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth + 1 &&
            [...document.querySelectorAll('.quick-groups,.quick-editor,.group-manager,.reply-workspace')]
            .every(el => el.scrollWidth <= el.clientWidth + 1)"""), (width, name, 'overflow')
        if screenshots:
            page.screenshot(path=screenshots / ('mail-quick-%s-%d.png' % (name, width)),
                            animations='disabled', full_page=True)

    def finish_pins(order):
        editor.get_by_text('保存常用（%d/8）' % len(order), exact=True).click()
        editor.wait_for(state='hidden')
        assert server.pins == order
        check_order([NAMES[i - 1] for i in order])

    def saved_body(response):
        if response.url != ORIGIN + BASE + 'compose_draft':
            return False
        data = response.request.post_data_json
        return (data['action'] == 'save' and data['channel'] == 'single'
                and data['subject'] == SUBJECT and data['body'] == BODY)

    try:
        page.goto(ORIGIN + '/market')
        check_order(NAMES)
        assert page.url == ORIGIN + '/market'
        expect(page.locator('.n-tabs-tab--active')).to_have_text('单发测试')
        expect(recipient).to_be_enabled()
        snapshot('single')

        quick.locator('.quick-adjust').click()
        editor.get_by_label('上移 官网询盘', exact=True).click()
        editor.locator('li', has_text='Facebook').get_by_text('移出', exact=True).click()
        assert server.pin_version == 1
        snapshot('adjust')
        finish_pins([2, 1, 4, 5, 6, 7, 8])
        quick.get_by_text('＋ 添加常用', exact=True).click()
        editor.get_by_label('添加到常用分组').select_option(label='Facebook')
        order = [2, 1, 4, 5, 6, 7, 8, 3]
        finish_pins(order)
        assert server.pin_version == 3
        names = [NAMES[i - 1] for i in order]

        # Draft persistence must exclude the single test recipient.
        recipient.fill(RECIPIENT)
        page.locator('.n-radio', has_text='手写正文').click()
        subject.fill(SUBJECT)
        with page.expect_response(saved_body):
            body.fill(BODY)
        expect(page.locator('.compose-draft:visible')).to_contain_text('草稿已保存')
        assert server.drafts['single']['body_mode'] == 'plain'
        assert server.drafts['amanda']['version'] == 0
        before = server.gets.count('single')
        page.reload()
        check_order(names)
        expect(page.locator('.compose-draft:visible')).to_contain_text('已恢复草稿')
        expect(subject).to_have_value(SUBJECT)
        expect(body).to_have_value(BODY)
        expect(recipient).to_have_value('')
        assert before >= 1 and server.gets.count('single') > before
        snapshot('restored')

        # A new navigation reads the same server-side order, including the re-added pin.
        page.goto(ORIGIN + '/mail-replies')
        check_order(names)
        rows = page.locator('.thread-list li')
        expect(rows).to_have_count(2)
        quick.get_by_text('官网询盘', exact=True).click()
        expect(rows).to_have_count(1)
        expect(rows.first).to_contain_text(BUYER)
        expect(page.get_by_label('按客户分组筛选会话')).to_have_value('2')
        snapshot('filtered')
        quick.get_by_text('全部', exact=True).click()
        expect(rows).to_have_count(2)
        quick.locator('.quick-adjust').click()
        editor.locator('li', has_text='官网询盘').get_by_text('编辑', exact=True).click()
        expect(manager.locator('h3 bdi')).to_have_text('官网询盘')
        change = manager.get_by_label('确认分组操作')
        marker = change.locator('.marker-notice')
        manager.get_by_text('删除分组', exact=True).click()
        expect(marker).to_contain_text('本组将不再标记「官网询盘」')
        expect(change).to_contain_text('不会删除客户、邮件或其他分组')
        change.get_by_text('取消', exact=True).click()
        manager.get_by_label('新分组名称', exact=True).fill('负责人 · Demo')
        manager.get_by_text('添加分组', exact=True).click()
        expect(marker).to_contain_text('本组将用于标记「负责人 · Demo」')
        expect(marker).not_to_contain_text('官网询盘')
        change.get_by_text('取消', exact=True).click()
        manager.get_by_text('改名', exact=True).click()
        manager.get_by_label('修改分组名称').fill(RENAME)
        manager.get_by_text('保存名称', exact=True).click()
        expect(marker).to_contain_text('本组将不再标记「官网询盘」')
        expect(change).to_contain_text('组内成员和邮件记录保持不变')
        snapshot('rename')
        assert server.groups[2]['name'] == '官网询盘'
        manager.get_by_text('确认改名', exact=True).click()
        manager.get_by_text('分组已更新。', exact=True).wait_for()
        manager.get_by_text('关闭', exact=True).click()
        manager.wait_for(state='hidden')
        names[0] = RENAME
        check_order(names)
        assert server.pins == order and server.pin_version == 3

        page.goto(ORIGIN + '/market')
        check_order(names)
        expect(body).to_have_value(BODY)
        page.locator('.n-tabs-tab', has_text='Amanda · 批量直发').click()
        expect(page.locator('.n-tabs-tab--active')).to_have_text('Amanda · 批量直发')
        check_order(names)
        page.get_by_role('button', name='查看最近的名单草稿').click()
        expect(page.get_by_text('没有已保存的名单草稿。', exact=True)).to_be_visible()
        quick.get_by_text('展会客户', exact=True).click()
        expect(manager.locator('h3 bdi')).to_have_text('展会客户')
        manager.get_by_text('全选当前结果（2）', exact=True).click()
        manager.get_by_text('使用所选邮箱（2）', exact=True).click()
        manager.wait_for(state='hidden')
        sheet = page.locator('.sheet-picker:visible')
        chosen = sheet.locator('.sheet-row')
        expect(chosen).to_have_count(2)
        expect(sheet.locator('.recipient-counts')).to_contain_text('已选 2 个')
        for addr in (BUYER, BUYER2):
            expect(chosen.filter(has_text=addr).get_by_role('checkbox')).to_have_attribute('aria-checked', 'true')
        expect(page.get_by_label('已选邮箱的公司往来')).to_contain_text('2 个邮箱未关联')
        snapshot('amanda')
        assert server.writes and all(w['channel'] == 'single' for w in server.writes)
        assert server.drafts['single']['body'] == BODY and server.drafts['single']['subject'] == SUBJECT
        assert not server.violations, server.violations
        print(width, 'passed: ordered pins, reply filter, rename, draft restore, Amanda selection, no delivery')
    finally:
        context.close()
        if server.violations:
            print(width, 'unexpected requests or script errors:', server.violations)


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Run without -O: assertions are required')
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', type=Path)
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        chromium = pw.chromium.launch()
        try:
            for viewport in (375, 768, 1280):
                exercise(chromium, args.dist.resolve(), viewport, args.screenshots)
        finally:
            chromium.close()
