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
    page.clock.install()
    page.set_default_timeout(7000)
    calls, violations = [], []
    now = int(time.time())
    recipient = 'buyer@example.invalid'
    subject = 'Re: Foodservice catalog'
    thread = dict(id='ws-' + 'a' * 32, recipient=recipient, subject=subject,
                  unread=1, draft_state='pending',
                  updated_at=now, can_reply=True, block_reason='', messages=[
                      dict(id='1', at=now-600, direction='out', state='accepted',
                           body='Hello, here is the information you requested.'),
                      dict(id='2', at=now-120, direction='in', state='received',
                           body='Can I have the product catalog?\n<img src="https://fixture.invalid/tracker">')])
    other = dict(thread, recipient='warehouse@example.invalid', id='ws-' + 'b' * 32, can_reply=False,
                 block_reason='此联系地址已退订。', subject='Re: Address update',
                 messages=[dict(id='3', at=now-30, direction='in', state='received', body='Unsubscribe')])
    sent = []
    inbox = dict(revision='first', unread=2, last_sync=now, sync_error=False, auto_sync=True, ai_enabled=False)
    reads, polls = [], []
    prefs = dict(version=0, mode='manual', presets=[], selected=0, instruction='')
    saved = []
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
            if action == 'preferences':
                if inp != {'action': 'get'}:
                    assert set(inp) == set(prefs) | {'action', 'confirmed'}
                    assert inp['action'] == 'save' and inp['confirmed'] is True and inp['version'] == prefs['version']
                    assert inp['presets'] == [dict(name='问候', body='Thanks for your message.')]
                    assert inp['selected'] == 0
                    saved.append(inp['mode'])
                    prefs.update({key: inp[key] for key in prefs}, version=len(saved))
                    inbox['revision'] = 'prefs' + str(len(saved))
                return ok(prefs)
            if action == 'inbox':
                if inp == {'action': 'status'}:
                    polls.append(inbox['revision'])
                    if inbox['revision'] == 'locked':
                        return req.fulfill(status=403, body='')
                else:
                    target = thread if inp['thread_id'] == thread['id'] else other
                    assert inp == dict(action='read', thread_id=target['id'], through_id=target['messages'][-1]['id'])
                    assert target['unread'] == 1
                    target['unread'] = 0
                    reads.append(inp)
                    inbox.update(revision='read' + str(len(reads)), unread=inbox['unread'] - 1)
                return ok(inbox)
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
    assert calls and all(item == ('threads', {'sync': False}) for item in calls)
    menu = page.locator('.nav-section a').evaluate_all('(nodes)=>nodes.map(n=>n.getAttribute("href"))')
    assert menu.index('/mail-replies') == menu.index('/market') + 1, menu
    assert page.locator('.history img, .history a, .history script').count() == 0
    assert '<img' in page.locator('.history').inner_text()

    group_filter = page.get_by_label('按客户分组筛选会话')
    group_button = page.get_by_role('button', name='客户分组', exact=True)
    draft = page.locator('.compose textarea')
    badge = page.locator('.nav-section .mail-unread')
    badge.wait_for()
    badge_color = badge.evaluate('(el) => getComputedStyle(el).backgroundColor')
    assert badge.inner_text() == '2' and badge_color == 'rgb(198, 36, 57)', (badge.inner_text(), badge_color, badge.evaluate('el => el.outerHTML'))
    assert page.locator('.thread-list .unread').count() == 2
    assert not reads and polls
    settings = page.locator('.settings-editor')
    page.get_by_role('button', name='回复设置', exact=True).click()
    settings.get_by_text('AI 回复未启用', exact=True).wait_for()
    assert settings.get_by_role('radio').count() == 2 and settings.get_by_label('人工审核').is_checked()
    assert settings.get_by_label('AI 要求').count() == 0 and not saved and draft.input_value() == ''
    if screenshots:
        page.screenshot(path=screenshots / ('mail-manual-%d.png' % width), animations='disabled')
    settings.get_by_text('取消', exact=True).click()
    settings.wait_for(state='hidden')
    inbox.update(revision='ai-on', ai_enabled=True)
    before_poll = len(polls)
    with page.expect_response(lambda r: r.url == ORIGIN + BASE + 'inbox'):
        page.clock.fast_forward(45001)
    assert len(polls) > before_poll and not reads
    page.get_by_text('AI 正在拟写', exact=False).wait_for()
    thread.update(draft_state='ready', draft='AI catalog draft.')
    inbox['revision'] = 'ready'
    page.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    discard = page.get_by_text('放弃 AI 草稿', exact=True)
    discard.wait_for()
    assert not reads and draft.input_value() == thread['draft']
    overflow = '''() => document.documentElement.scrollWidth <= innerWidth &&
          [...document.querySelectorAll('.reply-workspace,.reply-grid,.compose,.thread,.n-layout-scroll-container,.nav-section')]
          .every(el => el.scrollWidth <= el.clientWidth + 1)'''
    assert page.evaluate(overflow), (width, 'draft overflow')
    if screenshots:
        page.screenshot(path=screenshots / ('mail-inbox-%d.png' % width), full_page=True, animations='disabled')
    discard.click()
    assert draft.input_value() == ''
    page.get_by_text('标为已读（1）', exact=True).click()
    page.get_by_text('已读', exact=True).wait_for()
    assert len(reads) == 1 and badge.inner_text() == '1' and draft.input_value() == ''
    draft.fill('Preserve this draft.')
    thread['messages'].append(dict(id='19', at=now, direction='in', state='received', body='New question'))
    thread.update(draft='A new AI draft.', unread=1)
    inbox.update(revision='next', unread=2)
    page.evaluate("window.dispatchEvent(new Event('focus'))")
    page.locator('.history').get_by_text('New question', exact=True).wait_for()
    assert draft.input_value() == 'Preserve this draft.' and len(reads) == 1

    modes = ['预设原文自动回复', '自有服务器 AI 自动回复', '人工审核']
    for number, mode in enumerate(modes):
        page.get_by_role('button', name='回复设置', exact=True).click()
        settings.get_by_label(mode, exact=True).check()
        if number == 0:
            settings.get_by_text('添加预设', exact=True).click()
            settings.get_by_label('预设名称').fill('问候')
            settings.get_by_label('预设正文').fill('Thanks for your message.')
        if number == 1:
            settings.get_by_label('AI 要求').fill('Use plain English.')
        if number < 2:
            settings.get_by_text('核对自动回复', exact=True).click()
            settings.get_by_text('确认启用或更新自动回复', exact=True).wait_for()
            assert len(saved) == number
            assert settings.evaluate('(el) => el.scrollWidth <= el.clientWidth + 1')
            if screenshots and number == 0:
                page.screenshot(path=screenshots / ('mail-settings-%d.png' % width), animations='disabled')
            settings.get_by_text('确认自动回复并保存', exact=True).click()
        else:
            settings.get_by_text('保存回复设置', exact=True).click()
        settings.wait_for(state='hidden')
        page.locator('.mode-line strong', has_text=mode).wait_for()
    assert saved == ['preset', 'ai', 'manual'] and not sent
    insert = page.get_by_label('插入预设语句')
    insert.select_option('0')
    page.get_by_text('保留现有内容', exact=True).click()
    assert draft.input_value() == 'Preserve this draft.'
    insert.select_option('0')
    page.get_by_text('确认替换', exact=True).click()
    assert draft.input_value() == 'Thanks for your message.'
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
    assert all(item == ('threads', {'sync': False}) for item in calls)
    page.get_by_text('立即同步', exact=True).click()
    page.get_by_text('已检查 7 封来信', exact=False).wait_for()
    page.get_by_text(other['recipient'], exact=True).click()
    page.get_by_text(other['block_reason'], exact=True).wait_for()
    page.get_by_text(recipient, exact=True).click()
    badge.wait_for(state='detached')
    assert [item['through_id'] for item in reads] == ['2', '3', '19']
    assert draft.input_value() == 'Preserve this draft.'
    assert not sent
    for i, text in enumerate(['Here is our catalog.', 'Please let me know which sizes you need.']):
        page.locator('.compose textarea').fill(text)
        page.get_by_text('预览回复', exact=True).click()
        confirm = page.get_by_text('确认发送 1 封回复', exact=True)
        confirm.wait_for()
        assert group_button.is_disabled() and group_filter.is_disabled()
        assert len(sent) == i
        if i == 1:
            assert 'Here is our catalog.' in page.locator('.history').inner_text()
            assert page.evaluate(overflow), (width, 'overflow')
            if screenshots:
                page.screenshot(path=screenshots / ('mail-replies-%d.png' % width), full_page=True)
        confirm.click()
        page.get_by_text('阿里邮箱已受理 · ws-', exact=False).wait_for()
        page.locator('.history').get_by_text(text, exact=True).wait_for()
    assert len(sent) == 2 and sum(kind == 'threads' and args['sync'] for kind, args in calls) == 1
    inbox.update(revision='locked')
    page.evaluate("window.dispatchEvent(new Event('focus'))")
    page.get_by_text('暂时无法获取自动同步状态', exact=True).wait_for()
    assert badge.count() == 0
    assert not violations, violations
    context.close()
    print(width, 'passed, unread, AI draft, 45s polling, groups, settings, 2 simulated replies and 0 outgoing requests')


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
