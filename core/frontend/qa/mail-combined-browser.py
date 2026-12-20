"""Offline Amanda flow from mixed recipient sources to personalised review. No dispatch."""
import argparse
from pathlib import Path
from runpy import run_path
from uuid import UUID

from playwright.sync_api import expect, sync_playwright


quick = run_path(str(Path(__file__).with_name('mail-quick-browser.py')))
ORIGIN = quick['ORIGIN']
START = ORIGIN + '/market?mode=amanda'
EXCLUDED, GROUP = quick['BUYER'], quick['BUYER2']
SHEET, SINGLE, PASTED = 'sheet@example.invalid', 'single@example.invalid', 'pasted@example.invalid'
PEOPLE = {
    SHEET: ('Alice', 'Example Foods'),
    EXCLUDED: ('Robin', 'Example Grocery'),
    SINGLE: ('Bob', 'Example Market'),
    PASTED: ('Taylor', 'Example Kitchen'),
}
EXPECTED = {SHEET, SINGLE, PASTED, GROUP}
SUBJECT = 'Catalog for {{company}}'
BODY = 'Dear {{contact}},\n\nHere is the catalog.'


def letter(address):
    if address == GROUP:
        return dict(recipient=address, subject='Catalog for your team', body='Hello,\n\nHere is the catalog.')
    name, company = PEOPLE[address]
    return dict(recipient=address, subject='Catalog for ' + company,
                body=f'Dear {name},\n\nHere is the catalog.')


class CombinedFixture(quick['Fixture']):
    previews = 0

    def mail(self, action, inp):
        if action == 'groups':
            assert inp['action'] in ('list', 'shortcuts', 'members')
        if action == 'status':
            key = inp['review_id']
            assert key in range(len(self.saved) + 1)
            assert inp in (dict(review_id=key), dict(review_id=key, review_ids=[key]))
            data = super().mail(action, dict(review_id=0))
            data.update(enabled=True, block_reason='')
            return data
        if action == 'compose_draft' and inp['action'] == 'save':
            assert not any(value in str(inp) for addr, names in PEOPLE.items() for value in (addr, *names))
        if action == 'preview':
            assert len(self.saved) == 1 and not self.previews
            assert inp == dict(review_id=1, recipients=self.saved[0], batch_reviewed=True,
                               subject=SUBJECT, body=BODY,
                               personalized=[letter(addr) for addr in self.saved[0]])
            self.previews += 1
            preview = self.mail('status', dict(review_id=1))
            expires = self.now + 600
            preview.update({k: v for k, v in inp.items() if k != 'batch_reviewed'})
            preview.update(footer='Fixture signature and stop instructions', expires_at=expires,
                           fingerprint=str(expires) + '.' + 'a' * 64)
            return preview
        return super().mail(action, inp)

    def intercept(self, route):
        req = route.request
        if req.method == 'GET' and req.url == START:
            # Keep WebKit on the intercepted HTTP fixture for all assets.
            raw = (self.root / 'index.html').read_bytes()
            raw = raw.replace(b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
            return route.fulfill(body=raw, content_type='text/html; charset=utf-8')
        if req.url != ORIGIN + quick['BATCH'] + 'manual_submit':
            # The base fixture denies all external URLs and unknown actions, including dispatch.
            return super().intercept(route)
        try:
            assert req.method == 'POST' and not self.saved
            body = req.post_data_json
            assert set(body) == {'addresses', 'idempotency_key'}
            assert UUID(body['idempotency_key']).version == 4
            addresses = body['addresses'].split('\n')
            assert sorted(addresses) == sorted(EXPECTED), addresses
            self.saved.append(addresses)
            rows = [dict(email=a, delivery_address=a, status='eligible', company_ids=[],
                         reason='opt_in_without_matching_send') for a in addresses]
            review = dict(id=1, batch_id=0, created_by=1, created_at=self.now,
                          status='pending_review', recipient_count=len(rows),
                          snapshot=dict(batch_id=0, rows=rows))
            return route.fulfill(json=dict(code=0, success=True, data=review, msg='fixture'))
        except (AssertionError, KeyError, TypeError, ValueError) as exc:
            self.violations.append(('manual_submit', str(exc)))
            return route.abort()


def exercise(browser, dist, width, folder, device):
    server = CombinedFixture(dist)
    context = browser.new_context(**{**device, 'viewport': dict(width=width, height=960)},
                                  service_workers='block')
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
    sheet = page.locator('.sheet-picker:visible')
    counts = sheet.locator('.recipient-counts')
    rows = sheet.locator('.sheet-row')

    def button(label):
        return page.get_by_role('button', name=label, exact=True)

    def checkbox(addr):
        return rows.filter(has_text=addr).get_by_role('checkbox')

    def verify(all_addresses, selected):
        expect(rows).to_have_count(len(all_addresses))
        expect(counts).to_contain_text(f'共 {len(all_addresses)} 个邮箱')
        expect(counts).to_contain_text(f'已选 {len(selected)} 个')
        for addr in all_addresses:
            expect(checkbox(addr)).to_have_attribute('aria-checked', 'true' if addr in selected else 'false')
        assert not server.saved and not server.previews and not server.violations, server.violations

    def check_letter(container, addr):
        expect(container.locator('bdi')).to_have_text(addr)
        expect(container.locator('h4')).to_have_text(letter(addr)['subject'])
        expect(container.locator('pre')).to_have_text(letter(addr)['body'])

    def snapshot(stage):
        assert page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth + 1 &&
            [...document.querySelectorAll('.sheet-picker,.manual-entry,.recipient-sample,.review-sample')]
            .every(el=>el.scrollWidth<=el.clientWidth+1)"""), (width, stage, 'overflow')
        if folder:
            page.screenshot(path=folder / f'combined-{stage}-{width}.png', animations='disabled')
        assert not server.violations, server.violations

    try:
        page.goto(START)
        single = page.get_by_placeholder('输入一个邮箱地址')
        groups = page.locator('.quick-groups:visible')
        for item in (button('单个输入'), button('批量输入'), single, groups, sheet):
            expect(item).to_be_visible()
        csv = '邮箱,联系人,公司\n' + ''.join(','.join((a, *PEOPLE[a])) + '\n' for a in (SHEET, EXCLUDED))
        sheet.locator('input[type=file]').set_input_files(
            dict(name='customers.csv', mimeType='text/csv', buffer=csv.encode('utf-8-sig')))
        verify({SHEET, EXCLUDED}, set())
        button('全选本次导入（2）').click()
        checkbox(EXCLUDED).click()
        verify({SHEET, EXCLUDED}, {SHEET})

        single.fill(SINGLE)
        page.get_by_placeholder('联系人姓名').fill(PEOPLE[SINGLE][0])
        page.get_by_placeholder('公司名称').fill(PEOPLE[SINGLE][1])
        button('添加收件人').click()
        verify({SHEET, EXCLUDED, SINGLE}, {SHEET, SINGLE})
        button('批量输入').click()
        page.locator('textarea#manual-batch').fill(
            EXCLUDED.upper() + '；' + SHEET.upper() + '\n' + '\t'.join((PASTED, *PEOPLE[PASTED])))
        button('批量添加').click()
        verify(set(PEOPLE), EXPECTED - {GROUP})

        manager = page.locator('.group-manager')
        if width == 375:
            button('展会客户（2）').click()
        else:
            button('导入客户列表').click()
            manager.locator('.groups').get_by_text('展会客户', exact=True).click()
        expect(manager.locator('h3 bdi')).to_have_text('展会客户')
        manager.get_by_text('全选当前结果（2）', exact=True).click()
        manager.get_by_text('使用所选邮箱（2）', exact=True).click()
        expect(manager).to_be_hidden()
        everyone = set(PEOPLE) | {GROUP}
        verify(everyone, EXPECTED)
        expect(button('全选列表（5）')).to_be_enabled()
        checkbox(GROUP).click()
        verify(everyone, EXPECTED - {GROUP})
        checkbox(GROUP).click()
        verify(everyone, EXPECTED)
        counts.scroll_into_view_if_needed()
        snapshot('mixed')
        button('勾选与预览').click()
        expect(sheet.locator('.sheet-row').first).to_be_in_viewport()
        snapshot('list')
        button('去写邮件').click()
        expect(button('AI 个性化拟稿')).to_be_in_viewport()

        page.get_by_label('Amanda 邮件主题', exact=True).fill('Catalog for 【公司】')
        page.get_by_label('Amanda 纯文本正文', exact=True).fill('Dear 【联系人】,\n\nHere is the catalog.')
        expect(page.locator('.compose-draft:visible')).to_contain_text('草稿已保存')
        for address in (SINGLE, EXCLUDED, PASTED, GROUP):
            button('预览 ' + address).click()
            sample = page.locator('.recipient-sample')
            check_letter(sample, address)
            if address == EXCLUDED:
                snapshot('unchecked')
            button('关闭预览').click()
            expect(sample).to_be_hidden()
            verify(everyone, EXPECTED)

        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 4 人', exact=True)).to_be_visible()
        expect(counts).to_contain_text('审核发送已选 4 封')
        assert len(server.saved) == 1 and set(server.saved[0]) == EXPECTED
        button('下一步 · 写邮件').click()
        page.get_by_label('预览名单中的邮件', exact=True).select_option(value=SHEET)
        check_letter(page.locator('.recipient-sample'), SHEET)
        button('关闭预览').click()
        expect(page.locator('.recipient-sample')).to_be_hidden()
        expect(page.get_by_text('本次已选 4 人', exact=True)).to_be_visible()
        review = button('预览并审核邮件')
        expect(review).to_be_disabled()
        page.locator('.n-checkbox', has_text='我已核对本批').click()
        review.click()
        selector = page.get_by_label('选择预览收件人', exact=True)
        expect(selector.locator('option')).to_have_count(4)
        for address in (PASTED, SHEET, GROUP, SINGLE):
            selector.select_option(value=address)
            check_letter(page.locator('.review-sample'), address)
        expect(page.locator('.personal-review article')).to_have_count(4)
        assert server.previews == 1 and server.writes
        storage = page.evaluate('JSON.stringify([localStorage,sessionStorage])')
        assert all(addr not in storage for addr in everyone)
        snapshot('review')
        print(width, 'passed: mixed sources, deduplication, exclusions, counts, draft previews, selected payload, final review, no dispatch')
    except Exception:
        if folder:
            page.screenshot(path=folder / f'combined-failure-{width}.png')
        print(width, server.violations, page.locator('body').inner_text()[:1300])
        raise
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
