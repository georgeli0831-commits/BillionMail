"""Offline only. Five members, including two without a named contact. No dispatch route."""
import argparse
from pathlib import Path
from runpy import run_path
from uuid import UUID

from playwright.sync_api import expect, sync_playwright

quick = run_path(str(Path(__file__).with_name('mail-quick-browser.py')))
ORIGIN = quick['ORIGIN']
START = ORIGIN + '/market?mode=amanda'
PEOPLE = [dict(email=f'person{i}@example.invalid', company=org, contact=name) for i, (org, name)
          in enumerate([('Example Foods', 'Alex Bell'), ('Example Baker', 'Sam Miller'),
                        ('Kitchen North', 'Dani Moss'), ('Lake Supplies', ''), ('Cafe One', '')])]


class Profiles(quick['Fixture']):
    def __init__(self, root, people):
        super().__init__(root)
        self.people = people
        self.members[1] = [x['email'] for x in people]
        self.groups[1].update(count=len(people))
        self.complete = False

    def mail(self, action, inp):
        if action == 'status':
            assert inp in ({'review_id': 0}, {'review_id': 1}, {'review_id': 1, 'review_ids': [1]})
            return super().mail('status', {'review_id': 0})
        if action == 'groups':
            if inp['action'] == 'profiles':
                assert not self.complete and inp == dict(action='profiles', group_id=1, version=1,
                                                        confirmed=True, profiles=self.people)
                self.complete = True
                self.groups[1].update(version=2)
                inp = dict(action='members', group_id=1)
            assert inp['action'] in ('shortcuts', 'list', 'members')
            answer = super().mail('groups', inp)
            if self.complete and answer['group_id'] == 1:
                answer['profiles'] = self.people
            return answer
        if action == 'batch_draft':
            answer = self.batch_result(inp)
            if inp['action'] == 'get':
                answer['profiles'] = self.people
            return answer
        if action == 'compose_draft' and inp['action'] == 'save':
            assert not any(value and value in str(inp) for row in self.people for value in row.values())
        return super().mail(action, inp)

    def intercept(self, route):
        req = route.request
        if req.url == START and req.method == 'GET':
            raw = (self.root / 'index.html').read_bytes().replace(
                b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
            return route.fulfill(body=raw, content_type='text/html')
        if req.url == ORIGIN + '/api/email_template/all' and req.method == 'GET':
            return route.fulfill(json=dict(code=0, success=True, data=[
                dict(id=1, temp_name='Example', subject='Catalog for {{company}}',
                     html_content='<p>Dear {{contact}},</p><p>Catalog details.</p>'),
                dict(id=2, temp_name='No subject', subject='', html_content='<p>Catalog details.</p>')]))
        if req.url != ORIGIN + quick['BATCH'] + 'manual_submit':
            return super().intercept(route)
        try:
            body = req.post_data_json
            assert req.method == 'POST' and not self.saved and self.complete
            assert set(body) == {'addresses', 'idempotency_key'} and UUID(body['idempotency_key']).version == 4
            assert body['addresses'].splitlines() == self.members[1]
            self.saved.append(self.members[1])
            rows = [dict(email=a, delivery_address=a, status='eligible', company_ids=[],
                         reason='opt_in_without_matching_send') for a in self.members[1]]
            review = dict(batch_id=0, id=1, created_at=self.now, created_by=1, recipient_count=5,
                          status='pending_review', snapshot=dict(batch_id=0, rows=rows))
            return route.fulfill(json=dict(code=0, success=True, data=review))
        except Exception:
            self.violations.append('unexpected review payload')
            return route.abort()


def exercise(browser, dist, width, folder, device, people=PEOPLE):
    server = Profiles(dist, people)
    assert len(people) == 5 and sum(bool(p['contact']) for p in people) == 3
    def start():
        context = browser.new_context(**{**device, 'viewport': dict(width=width, height=960)},
                                      service_workers='block')
        context.route('**/*', server.intercept)
        if hasattr(context, 'route_web_socket'):
            def deny(sock):
                server.violations.append('WebSocket')
                sock.close()
            context.route_web_socket('**/*', deny)
        page = context.new_page()
        page.on('pageerror', lambda exc: server.violations.append('page error'))
        page.set_default_timeout(8500)
        page.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
            token:'synthetic-fixture',expire:Date.now()+900000}}))""")
        page.goto(START)
        expect(page.locator('.sheet-picker:visible')).to_have_count(1)
        return context, page

    def button(text):
        return page.get_by_role('button', name=text, exact=True)

    def snap(name):
        assert page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth + 1 &&
         [...document.querySelectorAll('.recipient-sample,.group-manager,.letter-editor,.sheet-picker')]
           .every(el=>el.scrollWidth<=el.clientWidth+1)""")
        if folder:
            page.screenshot(path=folder / f'{name}-{width}.png', animations='disabled')

    def verify(person, pending=False):
        sample = page.locator('.recipient-sample')
        expect(sample.locator('strong bdi').first).to_have_text(person['email'])
        expect(sample.locator('.preview-person')).to_contain_text(person['company'])
        if person['contact']:
            expect(sample.locator('.preview-person')).to_contain_text(person['contact'])
        expect(sample.locator('h4')).to_have_text('Catalog for ' + person['company'])
        who = person['contact'] or person['company']
        expect(sample.locator('pre')).to_have_text('Dear ' + who + ',\n\nCatalog details.')
        expect(sample.locator('.template-candidate')).to_have_count(int(pending))
        expect(sample.locator('.preview-sender')).to_contain_text('amanda@okwhiptrade.com')
        expect(sample.locator('.preview-signature')).to_contain_text('unsubscribe')
        if person is people[0]:
            snap('pending' if pending else 'restored')
        button('关闭预览').click()
        expect(sample).to_be_hidden()

    context, page = start()
    try:
        button('批量输入').click()
        page.locator('#manual-batch').fill('\n'.join('\t'.join(
            (row['email'], row['contact'], row['company'])) for row in people))
        button('批量添加').click()
        button('客户分组').click()
        manager = page.locator('.group-manager')
        manager.locator('.groups').get_by_text('展会客户', exact=True).click()
        button('补全客户资料（5）').click()
        expect(manager.locator('.profile-review li')).to_have_count(5)
        assert not server.complete
        button('确认补全客户资料').click()
        expect(manager.locator('.profile-label')).to_have_count(5)
        assert server.complete and not server.saved
        context.close()
        context, page = start()
        button('展会客户（5）').click()
        manager = page.locator('.group-manager')
        expect(manager.locator('.profile-label')).to_have_count(5)
        field = manager.get_by_placeholder('搜索邮箱、姓名或公司')
        field.fill(people[0]['contact'])
        expect(manager.locator('.members .n-checkbox')).to_have_count(1)
        field.fill('')
        button('全选当前结果（5）').click()
        snap('profiles')
        button('使用所选邮箱（5）').click()
        expect(page.locator('.recipient-counts')).to_contain_text('已选 5 个')
        for p in people:
            row = page.locator('.sheet-row').filter(has_text=p['email'])
            expect(row).to_contain_text(p['company'])
            if p['contact']:
                expect(row).to_contain_text(p['contact'])
        button('套用邮件模板').click()
        page.get_by_label('选择已有邮件模板').select_option('1')
        for p in people:
            button('预览 ' + p['email']).click()
            verify(p, True)
        assert not server.saved and not server.writes
        button('使用这份模板').click()
        button('保存草稿').click()
        expect(page.locator('.save-note')).to_contain_text('草稿已保存')
        assert server.drafts['amanda']['body'].startswith('Dear {{contact}},')
        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 5 人', exact=True)).to_be_visible()
        button('保存草稿').click()
        expect(page.locator('.save-note')).to_contain_text('草稿已保存')
        assert len(server.batches[(1,)]['draft']['copies']) == 5
        context.close()
        context, page = start()
        button('查看最近的名单草稿').click()
        page.get_by_role('button', name='名单 #1 · 1 组').click()
        expect(page.get_by_text('本次已选 5 人', exact=True)).to_be_visible()
        expect(page.get_by_label('Amanda 邮件主题', exact=True)).to_have_value('Catalog for 【公司】')
        for p in people:
            page.get_by_label('预览名单中的邮件', exact=True).select_option(value=p['email'])
            verify(p)
        expect(button('预览并审核邮件')).to_be_disabled()
        assert not server.violations
        print(width, 'passed: five profiles, name search, pending template, title, greeting, footer, save and reopen five copies, no dispatch')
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
