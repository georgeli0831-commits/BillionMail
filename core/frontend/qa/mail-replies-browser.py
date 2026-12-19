"""Run the built console against synthetic, in-memory Playwright routes only."""
import argparse
from pathlib import Path
from urllib.parse import urlsplit
import time

from playwright.sync_api import sync_playwright

ORIGIN = 'http://127.0.0.1:4360'
BASE = '/api/okwhip/v1/sourcing/batches/mail_amanda_'
SENDER = 'amanda@okwhiptrade.com'


def exercise(browser, root, width, screenshots):
    context = browser.new_context(viewport={'width': width, 'height': 920}, service_workers='block')
    page = context.new_page()
    page.set_default_timeout(7000)
    calls, violations = [], []
    now = int(time.time())
    recipient = 'buyer@example.invalid'
    subject = 'Re: Foodservice catalog'
    thread = dict(id='ws-' + 'a' * 32, recipient=recipient, subject=subject,
                  updated_at=now, can_reply=True, block_reason='', messages=[
                      dict(id='1', at=now-600, direction='out', state='accepted',
                           body='Hello, here is the information you requested.'),
                      dict(id='2', at=now-120, direction='in', state='received',
                           body='Can I have the product catalog?\n<img src="https://fixture.invalid/tracker">')])
    other = dict(thread, recipient='warehouse@example.invalid', id='ws-' + 'b' * 32, can_reply=False,
                 block_reason='此联系地址已退订。', subject='Re: Address update',
                 messages=[dict(id='3', at=now-30, direction='in', state='received', body='Unsubscribe')])
    sent = []
    members = []
    changes = []

    def route(req):
        url = urlsplit(req.request.url)
        path = url.path
        if (url.scheme + '://' + url.netloc) != ORIGIN:
            violations.append('unexpected origin')
            return req.abort()

        def ok(data):
            return req.fulfill(json={'code': 0, 'success': True, 'data': data, 'msg': 'fixture'})

        if path == '/api/languages/get':
            return ok(dict(current_language='zh', available_languages=[dict(cn='简体中文', name='zh')]))
        if path == '/api/settings/get_version':
            return ok({'version': 'fixture'})
        if path.startswith(BASE):
            assert url.query == '' and req.request.method == 'POST'
            headers = req.request.headers
            assert headers.get('authorization') == 'Bearer synthetic-fixture'
            assert headers.get('x-okwhip-login') == '1'
            action = path[len(BASE):]
            inp = req.request.post_data_json
            if action == 'groups':
                operation = inp['action']
                if operation == 'list':
                    assert inp == {'action': 'list'}
                elif operation == 'create':
                    assert inp == dict(action='create', name='展会客户', confirmed=True)
                    assert not changes
                    changes.append(operation)
                elif operation == 'members':
                    assert inp == {'action': 'members', 'group_id': 17}
                else:
                    assert operation in ('add', 'remove')
                    assert inp == dict(action=operation, recipients=[recipient], group_id=17,
                                       confirmed=True, version=len(changes))
                    if operation == 'add':
                        members.append(recipient)
                    else:
                        members.remove(recipient)
                    changes.append(operation)
                group = dict(id=17, name='展会客户', count=len(members), version=len(changes))
                return ok(dict(groups=[group] if changes else [], group_id=0 if operation == 'list' else 17,
                               recipients=members if operation != 'list' else []))
            calls.append((action, inp))
            if action == 'threads':
                assert set(inp) == {'sync'}
                return ok(dict(threads=[thread, other], scanned=7 if inp['sync'] else 0, synced=0,
                               daily_limit=50, remaining=45-len(sent)))
            assert inp['thread_id'] == thread['id']
            if action == 'reply_preview':
                assert set(inp) == {'thread_id', 'body'}
                end = now + 600
                return ok(dict(**inp, recipient=recipient, subject=subject, sender=SENDER, footer='Fixture · Unsubscribe',
                               expires_at=end, fingerprint=str(end) + '.' + 'c' * 64))
            if action == 'reply_dispatch':
                assert set(inp) == {'thread_id', 'body', 'fingerprint', 'confirmed'}
                assert inp['confirmed'] is True
                assert calls[-2] == ('reply_preview', {'body': inp['body'], 'thread_id': thread['id']})
                sent.append(inp['body'])
                thread['messages'].append(dict(id=str(len(sent)+3), at=now, direction='out',
                                               state='accepted', body=inp['body']))
                return ok(dict(recipient=recipient, reference='ws-' + str(len(sent)) * 32, state='accepted'))
        asset = root / ('index.html' if path == '/mail-replies' else path.lstrip('/'))
        if asset.resolve().is_relative_to(root) and asset.is_file() and req.request.method == 'GET':
            return req.fulfill(path=asset)
        violations.append(path)
        return req.abort()

    context.route('**/*', route)
    page.on('pageerror', lambda exc: violations.append(str(exc)[:80]))
    page.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    page.goto(ORIGIN + '/mail-replies')
    page.locator('.thread-list button').first.wait_for()
    assert calls == [('threads', {'sync': False})]
    menu = page.locator('.nav-section a').evaluate_all('(nodes)=>nodes.map(n=>n.getAttribute("href"))')
    assert menu.index('/mail-replies') == menu.index('/market') + 1, menu
    assert page.locator('.history img, .history a, .history script').count() == 0
    assert '<img' in page.locator('.history').inner_text()

    group_filter = page.get_by_label('按客户分组筛选会话')
    group_button = page.get_by_role('button', name='客户分组', exact=True)
    draft = page.locator('.compose textarea')
    draft.fill('Preserve this draft.')
    for index, label in enumerate(['加入', '移出']):
        group_button.click()
        modal = page.locator('.group-manager')
        if not index:
            modal.get_by_label('新分组名称').fill('展会客户')
            modal.get_by_text('添加分组', exact=True).click()
            modal.get_by_text('确认添加分组', exact=True).click()
            modal.get_by_text('分组已更新。', exact=True).wait_for()
            assert changes == ['create'] and members == []
        else:
            modal.locator('.groups button').first.click()
        modal.get_by_text(label + '当前勾选（1）', exact=True).click()
        modal.locator('.confirm-group').get_by_text(recipient, exact=True).wait_for()
        assert len(changes) == index + 1 and not sent
        assert modal.evaluate('(el) => el.scrollWidth <= el.clientWidth + 1'), (width, 'group overflow')
        modal.get_by_text('确认' + label + '分组', exact=True).click()
        modal.get_by_text('分组已更新。', exact=True).wait_for()
        modal.get_by_text('关闭', exact=True).click()
        modal.wait_for(state='hidden')
        if not index:
            group_filter.select_option('17')
            page.get_by_text('客户会话 · 1', exact=True).wait_for()
        else:
            page.get_by_text('客户会话 · 0', exact=True).wait_for()
            assert page.locator('.thread').count() == 0
            group_filter.select_option('0')
            page.get_by_text('客户会话 · 2', exact=True).wait_for()
            assert draft.input_value() == 'Preserve this draft.'
    assert changes == ['create', 'add', 'remove']
    assert calls == [('threads', {'sync': False})]
    page.get_by_text('同步 Amanda 来信', exact=True).click()
    page.get_by_text('已检查 7 封来信', exact=False).wait_for()
    page.get_by_text(other['recipient'], exact=True).click()
    page.get_by_text(other['block_reason'], exact=True).wait_for()
    page.get_by_text(recipient, exact=True).click()
    for i, text in enumerate(['Here is our catalog.', 'Please let me know which sizes you need.']):
        page.locator('.compose textarea').fill(text)
        page.get_by_text('预览回复', exact=True).click()
        confirm = page.get_by_text('确认发送 1 封回复', exact=True)
        confirm.wait_for()
        assert group_button.is_disabled() and group_filter.is_disabled()
        assert len(sent) == i
        if i == 1:
            assert 'Here is our catalog.' in page.locator('.history').inner_text()
            assert page.evaluate('''() => document.documentElement.scrollWidth <= innerWidth &&
              [...document.querySelectorAll('.reply-workspace,.reply-grid,.compose,.thread,.n-layout-scroll-container')]
              .every(el => el.scrollWidth <= el.clientWidth + 1)'''), (width, 'overflow')
            if screenshots:
                page.screenshot(path=screenshots / ('mail-replies-%d.png' % width), full_page=True)
        confirm.click()
        page.get_by_text('阿里邮箱已受理 · ws-', exact=False).wait_for()
        page.locator('.history').get_by_text(text, exact=True).wait_for()
    assert len(sent) == 2 and [args for kind, args in calls if kind == 'threads'] == [
        {'sync': False}, {'sync': True}, {'sync': False}, {'sync': False}]
    assert not violations, violations
    context.close()
    print(width, 'passed, group creation, addition, filter, removal, 2 simulated replies and 0 outgoing requests')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', type=Path)
    args = parser.parse_args()
    with sync_playwright() as pw:
        chromium = pw.chromium.launch()
        for viewport in (375, 768, 1280):
            exercise(chromium, args.dist.resolve(), viewport, args.screenshots)
        chromium.close()
