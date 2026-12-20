"""Run the built console against synthetic, in-memory Playwright routes only."""
import argparse
from pathlib import Path
from urllib.parse import urlsplit
import time

from playwright.sync_api import expect, sync_playwright

ORIGIN = 'http://127.0.0.1:4360'
BASE = '/api/okwhip/v1/sourcing/batches/mail_amanda_'
SENDER = 'amanda@okwhiptrade.com'


def exercise(browser, root, width, screenshots):
    height = {375: 812, 768: 1024, 1280: 920}[width]
    context = browser.new_context(viewport={'width': width, 'height': height},
                                  service_workers='block', has_touch=width <= 960)
    context.route_web_socket('**/*', lambda ws: ws.close())
    page = context.new_page()
    page.clock.install()
    page.set_default_timeout(7000)
    calls, violations = [], []
    compact = width <= 960
    engine = browser.browser_type.name
    now = int(time.time())
    recipient = 'buyer@example.invalid'
    subject = 'Re: Foodservice catalog'
    thread = dict(id='ws-' + 'a' * 32, recipient=recipient, subject=subject,
                  unread=1, draft_state='pending',
                  updated_at=now, can_reply=True, block_reason='', messages=[
                      dict(id='1', at=now-600, direction='out', state='accepted',
                           body='Hello, here is the information you requested.'),
                      dict(id='2', at=now-120, direction='in', state='received',
                           body='Can I have the product catalog?\n\nAmanda wrote:\n'
                                '> Product request\n> <img src="https://fixture.invalid/tracker">' )])
    other = dict(thread, recipient='warehouse@example.invalid', id='ws-' + 'b' * 32, can_reply=False,
                 block_reason='此联系地址已退订。', subject='Re: Address update',
                 messages=[dict(id='3', at=now-30, direction='in', state='received', body='Unsubscribe')])
    previous = dict(thread, id='ws-' + 'c' * 32, unread=0, subject='Re: Previous order',
                    updated_at=now-500, draft_state='disabled',
                    messages=[dict(id='10', at=now-500, direction='in', state='received', body='Thank you.')])
    pending = dict(thread, id='ws-' + 'e' * 32, unread=0, can_reply=False, can_plan=True, company='Demo Kitchen',
                   messages=thread['messages'][:1], draft_state='disabled')
    today = '2030-01-08'
    sent = []
    inbox = dict(revision='first', unread=2, last_sync=now, sync_error=False, auto_sync=True, ai_enabled=False)
    reads, polls = [], []
    prefs = dict(version=0, mode='manual', presets=[], selected=0, instruction='')
    saved = []
    members = []
    changes = []
    expected_changes = [('add', [other['recipient']]), ('remove', [other['recipient']]),
                        ('add', [recipient, other['recipient']]), ('remove', [recipient, other['recipient']])]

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
            if action == 'ai_draft':
                assert inp == dict(scenario='reply', language='en', tone='short', audience='general', confirmed=True)
                return ok(dict(subject='Test subject', body='Hi {{contact}},\n\nWhat works for {{company}}?'))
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
                if operation == 'shortcuts':
                    return ok(dict(groups=[dict(id=17, name='展会客户', count=len(members), version=len(changes))]
                                   if changes else [], group_id=0, recipients=[], pin_ids=[], pin_version=1))
                if operation == 'list':
                    assert inp == {'action': 'list'}
                elif operation == 'create':
                    assert inp == dict(action='create', name='展会客户', confirmed=True)
                    assert not changes
                    changes.append(operation)
                elif operation == 'members':
                    assert inp == {'action': 'members', 'group_id': 17}
                else:
                    expected_operation, addresses = expected_changes[len(changes)-1]
                    assert operation == expected_operation and sorted(inp['recipients']) == sorted(addresses)
                    assert inp == dict(action=operation, recipients=inp['recipients'], group_id=17,
                                       confirmed=True, version=len(changes))
                    if operation == 'add':
                        assert set(members).isdisjoint(inp['recipients'])
                        members.extend(inp['recipients'])
                    else:
                        for address in inp['recipients']:
                            members.remove(address)
                    changes.append(operation)
                group = dict(id=17, name='展会客户', count=len(members), version=len(changes))
                return ok(dict(groups=[group] if changes else [], group_id=0 if operation == 'list' else 17,
                               recipients=members if operation != 'list' else []))
            calls.append((action, inp))
            if action == 'followup':
                assert inp == dict(action='save', thread_id=pending['id'], version=0,
                                   date=today, request='Please send specifications', note='Packing details')
                pending.update(can_reply=True, followup=dict(status='open', date=today, version=1,
                               request=inp['request'], note=inp['note']))
                return ok(True)
            if action == 'threads':
                if inp.get('view') == 'feedback':
                    assert not inp['sync']
                    return ok(dict(threads=[], total=0, today=today, scanned=0, synced=0,
                                   daily_limit=50, remaining=45-len(sent)))
                if inp.get('view') in ('waiting', 'due', 'all'):
                    assert inp.get('query', 'Demo') == 'Demo' and not inp['sync']
                    return ok(dict(threads=[pending], total=1, today=today, scanned=0, synced=0,
                                   daily_limit=50, remaining=45-len(sent)))
                assert set(inp) == {'sync'}
                return ok(dict(threads=[thread, other, previous], scanned=7 if inp['sync'] else 0, synced=0,
                               daily_limit=50, remaining=45-len(sent)))
            if action == 'reply_preview' and inp['thread_id'] == pending['id']:
                assert inp['followup_version'] == 1 and inp['body'] == 'Requested packaging details'
                end = now + 600
                return ok(dict(**inp, recipient=recipient, subject=subject, sender=SENDER,
                               footer='Signature and unsubscribe', expires_at=end,
                               fingerprint=str(end) + '.' + 'e' * 64))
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
            if path == '/mail-replies' and engine == 'webkit':
                # Only the in-memory loopback fixture uses HTTP.
                html = asset.read_text().replace('<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', '')
                return req.fulfill(body=html, content_type='text/html; charset=utf-8')
            return req.fulfill(path=asset)
        violations.append(path)
        return req.abort()

    context.route('**/*', route)
    page.on('pageerror', lambda exc: violations.append(str(exc)[:80]))
    page.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    page.goto(ORIGIN + '/mail-replies')
    page.locator('.thread-list button').first.wait_for()
    page.wait_for_function("() => !!getComputedStyle(document.documentElement).getPropertyValue('--color-primary-1')")
    assert calls and all(item == ('threads', {'sync': False}) for item in calls)
    menu = page.locator('.nav-section a').evaluate_all('(nodes)=>nodes.map(n=>n.getAttribute("href"))')
    assert menu.index('/mail-replies') == menu.index('/market') + 1, menu
    mail_link = page.get_by_role('link', name='打开阿里邮箱')
    expect(mail_link).to_be_visible()
    expect(mail_link).to_have_attribute('href', 'https://qiye.aliyun.com/')
    assert set(mail_link.get_attribute('rel').split()) >= {'noopener', 'noreferrer'}
    expect(page.locator('.note')).to_contain_text('完整原文和附件')
    assert page.locator('.history img, .history a, .history script').count() == 0
    assert '<img' in page.locator('.history').text_content()
    quote = page.locator('.history details')
    assert not quote.evaluate('node => node.open')
    expect(page.locator('.thread-list .open-thread').first).to_be_in_viewport()
    if screenshots:
        page.screenshot(path=screenshots / ('reply-start-%d.png' % width), animations='disabled')
    page.get_by_text('看原信', exact=True).click()
    expect(page.locator('.history .out').first).to_be_in_viewport()
    page.get_by_text('最新消息', exact=True).click()
    quote.locator('summary').click()
    expect(quote.locator('pre')).to_contain_text('Product request')
    assert quote.evaluate('node => node.open')
    quote.locator('summary').click()
    page.get_by_text('写回复', exact=True).click()
    reply_body = page.get_by_role('textbox', name='回复正文')
    expect(reply_body).to_be_focused()
    assert reply_body.evaluate('el => el.clientHeight >= 115 && el.clientWidth < innerWidth')
    if compact:
        expect(reply_body).to_have_css('font-size', '16px')
        page.locator('.return-list').click()
        expect(page.locator('.thread-list .open-thread').first).to_be_in_viewport()
    if width <= 640:
        page.get_by_text('邮箱与同步', exact=True).click()
    assert not reads

    group_filter = page.get_by_label('按客户分组筛选会话')
    group_button = page.get_by_role('button', name='客户分组', exact=True)
    draft = page.locator('.compose textarea')
    badge = page.locator('.nav-section .mail-unread')
    badge.wait_for()
    badge_color = badge.evaluate('(el) => getComputedStyle(el).backgroundColor')
    assert badge.inner_text() == '2' and badge_color == 'rgb(198, 36, 57)', (badge.inner_text(), badge_color, badge.evaluate('el => el.outerHTML'))
    assert page.locator('.thread-list .unread').count() == 2
    assert not reads and polls

    def dialog_open(box):
        # WebKit may report a stable child rectangle before the parent
        # card finishes its opening motion. Wait for the actual card first.
        box.wait_for()
        box.evaluate("""el => new Promise(done => requestAnimationFrame(() =>
            requestAnimationFrame(() => done(true))))""")
        page.wait_for_function("""() => {
            const card = document.querySelector('.n-modal-container .n-modal')
            return card && getComputedStyle(card).opacity === '1' &&
                !card.closest('[class*="enter-active"],[class*="leave-active"]') &&
                !document.getAnimations().some(a => a.playState === 'running' &&
                    a.effect?.target?.closest('.n-modal-container') &&
                    Number.isFinite(a.effect?.getTiming()?.iterations))
        }""")

    def dialog_closed():
        page.locator('.n-modal-container .n-modal').wait_for(state='detached')

    settings = page.locator('.settings-editor')
    page.get_by_role('button', name='回复设置', exact=True).click()
    dialog_open(settings)
    settings.get_by_text('AI 回复未启用', exact=True).wait_for()
    assert settings.get_by_role('radio').count() == 2 and settings.get_by_label('人工审核').is_checked()
    assert settings.get_by_label('AI 要求').count() == 0 and not saved and draft.input_value() == ''
    if screenshots:
        page.screenshot(path=screenshots / ('mail-manual-%d.png' % width), animations='disabled')
    settings.get_by_text('取消', exact=True).click()
    settings.wait_for(state='hidden')
    dialog_closed()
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
    # Wait for the layout to settle after the settings modal closes.
    page.wait_for_function(overflow)
    assert page.evaluate(overflow), (width, 'draft overflow')
    if screenshots:
        page.screenshot(path=screenshots / ('mail-inbox-%d.png' % width), full_page=True, animations='disabled')
    discard.click()
    assert draft.input_value() == ''
    page.get_by_text('标为已读（1）', exact=True).wait_for()
    page.get_by_text('查看未读', exact=True).click()
    if compact:
        expect(page.locator('.thread-head h2')).to_be_in_viewport()
    page.locator('.thread-head').get_by_text('已读', exact=True).wait_for()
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
        dialog_open(settings)
        settings.get_by_text(mode, exact=True).click()
        expect(settings.get_by_label(mode, exact=True)).to_be_checked()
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
        dialog_closed()
        page.locator('.mode-line strong', has_text=mode).wait_for()
    assert saved == ['preset', 'ai', 'manual'] and not sent
    insert = page.get_by_label('插入预设语句')
    insert.select_option('0')
    page.get_by_text('保留现有内容', exact=True).click()
    assert draft.input_value() == 'Preserve this draft.'
    insert.select_option('0')
    page.get_by_text('追加到末尾', exact=True).click()
    assert draft.input_value() == 'Preserve this draft.\n\nThanks for your message.'
    page.get_by_text('撤销插入', exact=True).click()
    assert draft.input_value() == 'Preserve this draft.'
    insert.select_option('0')
    page.get_by_text('确认替换', exact=True).click()
    assert draft.input_value() == 'Thanks for your message.'
    draft.fill('Preserve this draft.')
    rows = page.locator('.thread-list li')
    checks = rows.locator('input[type=checkbox]')
    row_buttons = rows.locator('.row-group')
    select_all = page.locator('.group-selection input[type=checkbox]')
    batch = page.locator('.batch-group')
    search = page.get_by_placeholder('本页筛选邮箱、公司或主题')
    modal = page.locator('.group-manager')

    def unchanged():
        assert page.locator('.thread-head h2').inner_text().strip() == subject
        assert draft.input_value() == 'Preserve this draft.'
        assert [item['through_id'] for item in reads] == ['2']
        assert badge.inner_text() == '2' and not sent

    def selected(count):
        page.locator('.batch-group', has_text='批量分组（%d）' % count).wait_for()
        page.locator('.group-selection input[type=checkbox]:enabled').wait_for()
        assert batch.is_disabled() == (count == 0)
        unchanged()

    def close_groups():
        modal.get_by_text('关闭', exact=True).click()
        modal.wait_for(state='hidden')
        dialog_closed()

    def change_group(trigger, index):
        operation, addresses = expected_changes[index]
        label = '加入' if operation == 'add' else '移出'
        trigger.click()
        dialog_open(modal)
        if index == 0:
            modal.get_by_label('新分组名称').fill('展会客户')
            modal.get_by_text('添加分组', exact=True).click()
            modal.get_by_text('确认添加分组', exact=True).click()
            modal.get_by_text('分组已更新。', exact=True).wait_for()
            assert changes == ['create'] and members == []
        else:
            modal.locator('.groups button').first.click()
        modal.get_by_text(label + '此组（%d）' % len(addresses), exact=True).click()
        preview = modal.locator('.confirm-group .members bdi')
        preview.first.wait_for()
        assert sorted(preview.all_text_contents()) == sorted(addresses)
        if screenshots and index == 2:
            page.screenshot(path=screenshots / ('mail-group-confirm-%d.png' % width), animations='disabled')
        assert len(changes) == index + 1 and not sent
        assert modal.evaluate('(el) => el.scrollWidth <= el.clientWidth + 1'), (width, 'group overflow')
        modal.get_by_text('确认' + label + '分组', exact=True).click()
        modal.get_by_text('分组已更新。', exact=True).wait_for()
        close_groups()
        assert changes[-1] == operation

    # Opening a row action does not implicitly open that thread or use the active buyer.
    assert rows.count() == checks.count() == row_buttons.count() == 3
    selected(0)
    change_group(row_buttons.nth(1), 0)
    selected(0)
    group_button.click()
    dialog_open(modal)
    modal.locator('.groups button').first.click()
    modal.get_by_text('移出所选成员', exact=True).wait_for()
    assert not modal.get_by_text('加入此组', exact=False).count()
    close_groups()
    checks.first.check()
    selected(1)
    change_group(row_buttons.nth(1), 1)
    selected(1)
    assert checks.first.is_checked() and not checks.nth(1).is_checked()
    group_button.click()
    dialog_open(modal)
    modal.locator('.groups button').first.click()
    modal.get_by_text('加入此组（1）', exact=True).click()
    modal.locator('.confirm-group').get_by_text(recipient, exact=True).wait_for()
    modal.get_by_text('取消', exact=True).click()
    close_groups()
    assert changes == ['create', 'add', 'remove'] and not members
    page.locator('.clear-selection').click()
    selected(0)
    checks.nth(1).check()
    selected(1)
    checks.nth(1).uncheck()
    selected(0)

    # Two matching threads share a single contact. The warehouse is outside this search.
    search.fill('buyer')
    page.get_by_text('客户会话 · 2', exact=True).wait_for()
    select_all.check()
    selected(1)
    assert checks.count() == 2 and all(checks.nth(i).is_checked() for i in range(2))
    select_all.uncheck()
    selected(0)
    search.fill('')
    page.get_by_text('客户会话 · 3', exact=True).wait_for()
    select_all.check()
    selected(2)
    assert page.evaluate(overflow), (width, 'selection overflow')
    assert page.locator('.thread-list,.group-selection,.thread-list li').evaluate_all(
        'nodes => nodes.every(el => el.scrollWidth <= el.clientWidth + 1)'), (width, 'row overflow')
    if screenshots:
        page.screenshot(path=screenshots / ('mail-selection-%d.png' % width), full_page=True, animations='disabled')
    change_group(batch, 2)
    unchanged()
    group_filter.select_option('17')
    page.get_by_text('客户会话 · 3', exact=True).wait_for()
    select_all.check()
    selected(2)
    change_group(batch, 3)
    page.get_by_text('客户会话 · 0', exact=True).wait_for()
    assert page.locator('.thread').count() == 0
    group_filter.select_option('0')
    page.get_by_text('客户会话 · 3', exact=True).wait_for()
    unchanged()
    assert changes == ['create', 'add', 'remove', 'add', 'remove'] and not members
    assert all(item == ('threads', {'sync': False}) for item in calls)
    page.get_by_text('立即同步', exact=True).click()
    page.get_by_text('已检查 7 封来信', exact=False).wait_for()
    rows.nth(1).locator('button').first.click()
    page.get_by_text(other['block_reason'], exact=True).wait_for()
    rows.first.locator('button').first.click()
    badge.wait_for(state='detached')
    assert [item['through_id'] for item in reads] == ['2', '3', '19']
    assert draft.input_value() == 'Preserve this draft.'
    assert not sent
    writer = page.locator('.compose .mail-writer')
    writer.get_by_text('AI 拟回复', exact=True).click()
    writer.get_by_text('生成草稿', exact=True).click()
    writer.get_by_text('确认替换现有正文', exact=True).wait_for()
    assert draft.input_value() == 'Preserve this draft.'
    assert 'Hi there,' in writer.inner_text() and 'your team' in writer.inner_text()
    assert page.evaluate(overflow), (width, 'manual AI draft overflow')
    if screenshots:
        page.screenshot(path=screenshots / ('manual-ai-reply-%d.png' % width), full_page=True)
    writer.get_by_text('确认替换现有正文', exact=True).click()
    assert draft.input_value() == 'Hi there,\n\nWhat works for your team?' and not sent
    page.get_by_text('撤销插入', exact=True).click()
    assert draft.input_value() == 'Preserve this draft.'
    draft.fill('Preview only, awaiting manual edits.')
    page.get_by_text('预览回复', exact=True).click()
    expect(page.get_by_text('确认本次回复', exact=True)).to_be_in_viewport()
    page.get_by_text('返回修改', exact=True).click()
    assert draft.input_value() == 'Preview only, awaiting manual edits.' and not sent
    assert not page.get_by_text('确认发送 1 封回复', exact=True).count()
    assert not page.evaluate('JSON.stringify(localStorage).includes("Preview only")')
    if screenshots:
        page.screenshot(path=screenshots / ('reply-edit-%d.png' % width), animations='disabled')
    for i, text in enumerate(['Here is our catalog.', 'Please let me know which sizes you need.']):
        checks.first.check()
        assert not batch.is_disabled()
        page.locator('.compose textarea').fill(text)
        page.get_by_text('预览回复', exact=True).click()
        confirm = page.get_by_text('确认发送 1 封回复', exact=True)
        confirm.wait_for()
        assert group_button.is_disabled() and group_filter.is_disabled()
        assert batch.is_disabled() and select_all.is_disabled() and page.locator('.clear-selection').is_disabled()
        assert checks.count() == row_buttons.count() == 3
        assert all(checks.nth(n).is_disabled() and row_buttons.nth(n).is_disabled() for n in range(3))
        assert len(sent) == i
        if i == 1:
            assert 'Here is our catalog.' in page.locator('.history').inner_text()
            assert page.evaluate(overflow), (width, 'overflow')
            if screenshots:
                page.screenshot(path=screenshots / ('mail-replies-%d.png' % width), full_page=True)
        confirm.click()
        page.get_by_text('阿里邮箱已受理 · ' + recipient, exact=True).wait_for()
        page.locator('.history').get_by_text(text, exact=True).wait_for()
    assert len(sent) == 2 and sum(kind == 'threads' and args['sync'] for kind, args in calls) == 1
    page.get_by_text('退信与退订', exact=True).click()
    page.get_by_text('暂无退信、拒收、退订或投诉记录', exact=True).wait_for()
    page.get_by_label('按公司名或邮箱跨页查找').fill('Demo')
    page.get_by_text('查找', exact=True).click()
    expect(page.locator('.empty')).to_contain_text('请改用邮箱查找')
    assert page.evaluate(overflow)
    if screenshots:
        page.screenshot(path=screenshots / ('search-%d.png' % width), full_page=True, animations='disabled')
    page.get_by_text('查全部往来', exact=True).click()
    expect(page.locator('.thread-list')).to_contain_text('Demo Kitchen')
    assert calls[-1] == ('threads', dict(sync=False, query='Demo', view='all'))
    assert len(sent) == 2 and len(reads) == 3
    page.get_by_text('仅发未回', exact=True).click()
    page.get_by_text('登记原信补件', exact=True).click()
    form = page.locator('.plan-form')
    form.locator('input').nth(0).fill('Please send specifications')
    form.locator('input').nth(1).fill('Packing details')
    form.get_by_text('保存提醒', exact=True).click()
    page.get_by_text('修改提醒', exact=True).wait_for()
    page.get_by_text('今日待跟进', exact=True).click()
    page.get_by_text('基于原信补充资料', exact=True).wait_for()
    draft.fill('Requested packaging details')
    page.get_by_text('预览补件', exact=True).click()
    page.get_by_text('确认发送 1 封补件', exact=True).wait_for()
    assert page.evaluate(overflow) and len(sent) == 2
    if screenshots:
        page.screenshot(path=screenshots / ('followup-%d.png' % width), full_page=True, animations='disabled')
    page.get_by_text('返回修改', exact=True).click()
    inbox.update(revision='locked')
    page.evaluate("window.dispatchEvent(new Event('focus'))")
    page.get_by_text('暂时无法获取自动同步状态', exact=True).wait_for()
    assert badge.count() == 0
    assert not violations, violations
    context.close()
    print(width, 'passed, unread, AI draft, 45s polling, single/batch grouping, settings, 2 simulated replies and 0 outgoing requests')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', type=Path)
    parser.add_argument('--engine', choices=('chromium', 'webkit'), default='chromium')
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        with getattr(pw, args.engine).launch() as browser:
            for viewport in (375, 768, 1280):
                exercise(browser, args.dist.resolve(), viewport, args.screenshots)
