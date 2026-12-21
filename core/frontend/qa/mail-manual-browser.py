"""Offline acceptance of Amanda manual entry, detection and review. All HTTP routes are synthetic."""
import argparse
import hashlib
from pathlib import Path
from runpy import run_path
from urllib.parse import urlsplit
from uuid import UUID

from playwright.sync_api import expect, sync_playwright


fixture = run_path(str(Path(__file__).with_name('mail-quick-browser.py')))
ORIGIN = fixture['ORIGIN']
FIRST = 'First@example.invalid'
OTHER = 'other@example.invalid'
SENT = 'sent@example.invalid'
PENDING = 'pending@example.invalid'


class ManualFixture(fixture['Fixture']):
    def __init__(self, dist):
        super().__init__(dist)
        self.queries = 0

    def mail(self, action, inp):
        if action == 'batch_draft' and inp['action'] == 'get' and inp['review_ids'] == [3]:
            batch = self.batch_result(inp)
            batch.update(eligible=[SENT], last_sent_at=[self.now])
            return batch
        if action == 'status':
            assert inp.get('review_id') in range(0, len(self.saved) + 1)
            assert inp == dict(review_id=inp['review_id']) or inp == dict(
                review_id=inp['review_id'], review_ids=[inp['review_id']])
            return super().mail(action, dict(review_id=0))
        if action != 'send_index':
            return super().mail(action, inp)
        assert inp == {}
        self.queries += 1
        salt = 'd' * 32

        def key(address):
            return hashlib.sha256((salt + ':' + address).encode()).hexdigest()

        return dict(salt=salt, companies=[], rows=[
            dict(key=key(SENT), sent_at=self.now, pending=False),
            dict(key=key(PENDING), sent_at=self.now, pending=True)])

    def intercept(self, route):
        req = route.request
        url = urlsplit(req.url)
        if url.path != fixture['BATCH'] + 'manual_submit':
            return super().intercept(route)
        assert req.url == ORIGIN + url.path and req.method == 'POST'
        body = req.post_data_json
        assert set(body) == {'addresses', 'idempotency_key'}
        assert UUID(body['idempotency_key']).version == 4
        addrs = body['addresses'].split('\n')
        assert addrs == [[FIRST, OTHER], [FIRST], [SENT, PENDING]][len(self.saved)]
        self.saved.append(addrs)
        rows = [dict(email=a.lower(), delivery_address=a, status='eligible', company_ids=[],
                     reason='opt_in_without_matching_send') for a in addrs]
        if addrs == [SENT, PENDING]:
            rows[0].update(status='already_sent', reason='positive_send_evidence',
                           history_source='outreach', last_sent_at=self.now)
            rows[1].update(status='review', reason='pending_or_unknown_send',
                           history_source='outreach', last_sent_at=self.now)
        review = dict(id=len(self.saved), batch_id=0, created_by=1, created_at=self.now,
                      status='pending_review', recipient_count=len(rows),
                      snapshot=dict(batch_id=0, rows=rows))
        return route.fulfill(json=dict(code=0, success=True, data=review, msg='fixture'))


def exercise(browser, dist, width, folder):
    server = ManualFixture(dist)
    context = browser.new_context(viewport=dict(width=width, height=960), service_workers='block')
    context.route('**/*', server.intercept)
    if hasattr(context, 'route_web_socket'):
        context.route_web_socket('**/*', lambda sock: sock.close())
    page = context.new_page()
    page.set_default_timeout(6500)
    page.on('pageerror', lambda exc: server.violations.append(str(exc)[:120]))
    page.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")

    def button(label):
        return page.get_by_role('button', name=label, exact=True)

    def snapshot(name):
        assert page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth + 1 &&
            [...document.querySelectorAll('.sheet-picker,.manual-entry')].every(
            el=>el.scrollWidth<=el.clientWidth+1)"""), (width, name, 'overflow')
        if folder:
            page.screenshot(path=folder / f'manual-{name}-{width}.png', animations='disabled')
        assert not server.violations, server.violations

    try:
        page.goto(ORIGIN + '/market?mode=amanda')
        save = button('核对并保存所选名单')
        verify = button('核对是否发过')
        single = button('单个输入')
        many = button('批量输入')
        expect(save).to_be_disabled()
        for item in [verify, single, many]:
            expect(item).to_be_enabled()
        sheet = page.locator('.sheet-picker:visible')
        expect(sheet).to_have_count(1)
        counts = sheet.locator('.recipient-counts')

        def selection(total, selected):
            expect(counts).to_contain_text(f'共 {total} 个邮箱')
            expect(counts).to_contain_text(f'已选 {selected} 个')
            expect(sheet.locator('.sheet-row')).to_have_count(total)

        if width == 1280:
            left, right = single.bounding_box(), many.bounding_box()
            assert round(left['y']) == round(right['y']) and left['x'] < right['x']
            assert verify.bounding_box()['y'] > left['y']
        snapshot('blank')
        verify.click()
        expect(page.get_by_text('请先选择表格或手动输入邮箱', exact=False)).to_be_visible()
        assert server.queries == 0
        single.click()
        field = sheet.get_by_placeholder('输入一个邮箱地址')
        field.fill(FIRST)
        sheet.get_by_placeholder('联系人姓名').fill('Manual Name')
        sheet.get_by_placeholder('公司名称').fill('Manual Company')
        snapshot('single')
        button('添加收件人').click()
        expect(sheet).to_contain_text('未查到 1')
        selection(1, 1)
        field.fill(OTHER)
        expect(save).to_be_disabled()
        verify.click()
        expect(sheet).to_contain_text('未查到 2')
        selection(2, 2)
        many.click()
        box = sheet.locator('textarea#manual-batch')
        box.fill('bad-address')
        button('批量添加').click()
        expect(sheet).to_contain_text('邮箱格式不正确')
        expect(save).to_be_disabled()
        box.fill(FIRST.lower() + '；' + SENT + ', ' + PENDING + '\nextra@example.invalid\tExtra\tExample')
        button('批量添加').click()
        expect(sheet).to_contain_text('跳过 1 个重复邮箱')
        selection(5, 5)
        expect(sheet).to_contain_text('已发过 1')
        expect(sheet).to_contain_text('结果待核实 1')
        expect(sheet).to_contain_text('未查到 3')
        expect(sheet).to_contain_text('Manual Name')
        expect(sheet).to_contain_text('Extra')
        snapshot('batch')
        button('只选未查到记录（3）').click()
        sheet.locator('.sheet-row', has_text='extra@').get_by_role('checkbox').click()
        selection(5, 2)
        button('移除 ' + SENT).click()
        expect(sheet).to_contain_text('已发过 0')
        selection(4, 2)
        queries = server.queries
        with page.expect_response(lambda r: r.url == ORIGIN + fixture['BASE'] + 'send_index'):
            verify.click()
        assert server.queries == queries + 1 and not server.saved
        save.click()
        expect(page.get_by_text('本次已选 2 人', exact=True)).to_be_visible()
        button('清空手动名单').click()
        expect(sheet.locator('.sheet-row')).to_have_count(0)
        expect(save).to_be_disabled()
        expect(sheet).not_to_contain_text('Manual Name')
        expect(sheet.locator('input[type=file]')).to_be_enabled()
        sheet.locator('input[type=file]').set_input_files(dict(
            name='test.csv', mimeType='text/csv', buffer=('Email,Contact,Company\n' + FIRST +
                                                        ',Sheet Name,Sheet Company\n').encode()))
        expect(sheet).to_contain_text('未查到 1')
        button('全选本次导入（1）').click()
        expect(sheet).to_contain_text('Sheet Name')
        # Removing one source must never clear the other or restore a stale selection.
        single.click()
        field.fill(OTHER)
        button('添加收件人').click()
        selection(2, 2)
        button('清空手动名单').click()
        selection(1, 1)
        expect(sheet).to_contain_text('Sheet Name')
        expect(sheet).not_to_contain_text(OTHER)
        save.click()
        expect(page.get_by_text('本次已选 1 人', exact=True)).to_be_visible()
        expect(page.locator('.save-note')).to_contain_text('名单草稿已加密保存')
        field.fill(OTHER)
        button('添加收件人').click()
        selection(2, 2)
        button('移除表格').click()
        selection(1, 1)
        expect(sheet).to_contain_text(OTHER)
        expect(sheet).not_to_contain_text('Sheet Name')
        button('清空手动名单').click()
        expect(sheet.locator('.sheet-row')).to_have_count(0)
        expect(save).to_be_disabled()
        assert server.saved == [[FIRST, OTHER], [FIRST]] and not server.writes
        assert server.batch_reads == [(1,), (2,)]
        # The first list closes immediately; the second waits for automatic save.
        # Neither may inherit a later selection or include imported profile fields.
        assert server.batches == {
            (i,): dict(version=1, updated_at=server.now, draft=dict(
                recipients=rows, copies=[], individual=False, subject='', body=''))
            for i, rows in enumerate(server.saved, 1)
        }
        # A prior acceptance is a reminder. A later unresolved attempt still blocks.
        many.click()
        box.fill(SENT + ', ' + PENDING + ', ' + SENT)
        button('批量添加').click()
        selection(2, 2)
        expect(sheet).to_contain_text('已发过仅作提醒')
        expect(sheet).to_contain_text('结果待核实 1')
        expect(sheet.locator('.sheet-row', has_text=PENDING)).to_contain_text('另有待核实')
        button('清空选择').click()
        button('全选列表（2）').click()
        selection(2, 2)
        save.click()
        expect(page.get_by_text('本次已选 1 人', exact=True)).to_be_visible()
        expect(page.locator('.addresses .sent-mark')).to_contain_text('已发过')
        expect(page.locator('.addresses')).to_contain_text(SENT)
        expect(page.locator('.addresses')).not_to_contain_text(PENDING)
        expect(page.locator('.save-note')).to_contain_text('名单草稿已加密保存')
        assert server.batches[(3,)]['draft']['recipients'] == [SENT]
        assert not server.violations, server.violations
        print(width, 'passed: manual entry, batch paste, duplicate, detection, repeat marker, pending exclusion, no delivery')
    except Exception:
        if folder:
            page.screenshot(path=folder / f'failure-{width}.png')
        print(server.violations, page.locator('body').inner_text()[:670])
        raise
    finally:
        context.close()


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
            for viewport in (1280, 768, 375):
                exercise(chromium, args.dist.resolve(), viewport, args.screenshots)
        finally:
            chromium.close()
