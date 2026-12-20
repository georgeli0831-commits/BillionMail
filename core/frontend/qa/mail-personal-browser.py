"""Offline only: test two individual drafts, edits and final review with all dispatch routes denied."""
import argparse
from pathlib import Path
from runpy import run_path

from playwright.sync_api import expect, sync_playwright


manual = run_path(str(Path(__file__).with_name('mail-manual-browser.py')))
ORIGIN, FIRST, OTHER = manual['ORIGIN'], manual['FIRST'], manual['OTHER']
SUBJECT = 'Your enquiry for {{company}}'
BODY = 'Hi {{contact}},\n\nWould a short catalog help {{company}}?'
FIRST_TITLE = 'Your enquiry for Example A'
SECOND_TITLE = 'Your enquiry for Example B'
FIRST_COPY = 'Hi Alice,\n\nWould a short catalog help Example A?'
SECOND_COPY = 'Hi Bob,\n\nWould a short catalog help Example B?'


class PersonalFixture(manual['ManualFixture']):
    ai_calls = 0
    previews = 0

    def mail(self, action, inp):
        if action == 'status':
            data = super().mail(action, inp)
            data.update(enabled=True, block_reason='')
            return data
        if action == 'ai_draft':
            assert inp == dict(scenario='intro' if not self.ai_calls else 'quote', tone='short', audience='general', language='en', confirmed=True)
            self.ai_calls += 1
            if self.ai_calls == 2:
                return dict(subject='Quote for {{company}}', body='Hi {{contact}},\n\nWhat volumes would {{company}} need?')
            return dict(subject=SUBJECT, body=BODY)
        if action == 'preview':
            assert inp == dict(review_id=1, recipients=[FIRST, OTHER], batch_reviewed=True,
                               subject=SUBJECT, body=BODY,
                               personalized=[
                                   dict(recipient=FIRST, subject='First edited', body=FIRST_COPY + ' First edit.'),
                                   dict(recipient=OTHER, subject='Second edited', body=SECOND_COPY + ' Second edit.')])
            self.previews += 1
            preview = self.mail('status', dict(review_id=1))
            expires = self.now + 600
            preview.update({k: v for k, v in inp.items() if k != 'batch_reviewed'})
            preview.update(footer='Fixture signature and stop instructions', expires_at=expires,
                           fingerprint=str(expires) + '.' + 'a' * 64)
            return preview
        if action == 'compose_draft' and inp['action'] == 'save':
            # The common draft must never receive personal names or individual edits.
            assert inp['subject'] == SUBJECT and inp['body'] == BODY
        if action == 'dispatch':
            raise AssertionError('unexpected dispatch')
        return super().mail(action, inp)


def exercise(browser, dist, width, folder):
    server = PersonalFixture(dist)
    context = browser.new_context(viewport=dict(width=width, height=970), service_workers='block')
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
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth + 1'), (width, name, 'overflow')
        if folder:
            page.screenshot(path=folder / f'personal-{name}-{width}.png', animations='disabled')
        assert not server.violations, server.violations

    try:
        page.goto(ORIGIN + '/market?mode=amanda')
        button('批量输入').click()
        picker = page.locator('.sheet-picker:visible')
        picker.locator('textarea#manual-batch').fill(FIRST + '\tAlice\tExample A\n' + OTHER + '\tBob\tExample B')
        button('批量添加').click()
        expect(picker).to_contain_text('未查到 2')
        # Start with an unbound common template, then keep list edits isolated.
        button('AI 个性化拟稿').click()
        assert not server.ai_calls
        button('生成草稿').click()
        expect(page.locator('.proposal')).to_contain_text(BODY)
        assert server.ai_calls == 1
        button('使用这份草稿').click()
        expect(page.locator('.compose-draft:visible')).to_contain_text('草稿已保存')
        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 2 人', exact=True)).to_be_visible()
        button('下一步 · 写邮件').click()
        editor = page.locator('.personal-copy')
        title = editor.locator('input')
        body = editor.locator('textarea')
        select = editor.locator('.choose-copy')
        expect(select).to_have_value('0')
        expect(title).to_have_value(FIRST_TITLE)
        expect(body).to_have_value(FIRST_COPY)
        title.fill('First edited')
        body.fill(FIRST_COPY + ' First edit.')
        button('下一封').click()
        expect(select).to_have_value('1')
        expect(title).to_have_value(SECOND_TITLE)
        expect(body).to_have_value(SECOND_COPY)
        button('AI 单独为此人拟稿').click()
        editor.locator('.writer-controls select').first.select_option('quote')
        button('生成草稿').click()
        button('确认替换现有正文').click()
        expect(title).to_have_value('Quote for Example B')
        expect(body).to_have_value('Hi Bob,\n\nWhat volumes would Example B need?')
        button('恢复共用文案').click()
        expect(body).to_have_value(SECOND_COPY)
        title.fill('Second edited')
        body.fill(SECOND_COPY + ' Second edit.')
        button('上一封').click()
        expect(title).to_have_value('First edited')
        expect(body).to_have_value(FIRST_COPY + ' First edit.')
        button('保存草稿').click()
        expect(page.locator('.save-note')).to_contain_text('草稿已保存')
        assert server.batches[(1,)]['draft']['copies'][0]['subject'] == 'First edited'
        assert not server.previews
        snapshot('edited')
        preview = button('预览并审核邮件')
        expect(preview).to_be_disabled()
        approved = page.locator('.n-checkbox', has_text='我已核对本批')
        approved.click()
        expect(preview).to_be_enabled()
        title.fill('Check changed copy')
        expect(preview).to_be_disabled()
        title.fill('First edited')
        approved.click()
        preview.click()
        articles = page.locator('.personal-review article')
        expect(articles).to_have_count(2)
        for i, (address, subject, content) in enumerate([
            (FIRST, 'First edited', FIRST_COPY + ' First edit.'),
            (OTHER, 'Second edited', SECOND_COPY + ' Second edit.'),
        ]):
            target = articles.nth(i)
            expect(target.locator('strong')).to_contain_text(address)
            expect(target.locator('h4')).to_have_text(subject)
            expect(target.locator('pre')).to_have_text(content)
        expect(button('审核通过，进入发送确认')).to_be_disabled()
        expect(page.locator('.signature:visible')).to_have_text('Fixture signature and stop instructions')
        snapshot('reviewed')
        button('返回修改').click()
        expect(preview).to_be_disabled()
        expect(body).to_have_value(FIRST_COPY + ' First edit.')
        button('清空手动名单').click()
        expect(picker.locator('.sheet-row')).to_have_count(0)
        expect(button('核对并保存所选名单')).to_be_disabled()
        expect(picker.locator('input[type=file]')).to_be_enabled()
        picker.locator('input[type=file]').set_input_files(dict(
            name='isolated.csv', mimeType='text/csv', buffer=('Email,Contact,Company\n' + FIRST +
                                                            ',Sandy,Example Sheet\n').encode()))
        expect(picker).to_contain_text('未查到 1')
        expect(picker).not_to_contain_text('Alice')
        expect(picker).to_contain_text('Sandy')
        button('全选本次导入（1）').click()
        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 1 人', exact=True)).to_be_visible()
        expect(title).to_have_value('Your enquiry for Example Sheet')
        expect(body).to_have_value('Hi Sandy,\n\nWould a short catalog help Example Sheet?')
        assert server.drafts['amanda']['body'] == BODY
        assert server.batches[(1,)]['draft']['recipients'] == [FIRST, OTHER]
        assert [item['subject'] for item in server.batches[(1,)]['draft']['copies']] == [
            'First edited', 'Second edited']
        # A new browser context has no local state and can only recover server drafts.
        context.close()
        context = browser.new_context(viewport=dict(width=width, height=970), service_workers='block')
        context.route('**/*', server.intercept)
        if hasattr(context, 'route_web_socket'):
            context.route_web_socket('**/*', lambda sock: sock.close())
        page = context.new_page()
        page.set_default_timeout(6500)
        page.on('pageerror', lambda exc: server.violations.append(str(exc)[:120]))
        page.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
            token:'synthetic-fixture',expire:Date.now()+900000}}))""")
        page.goto(ORIGIN + '/market?mode=amanda')
        button('查看最近的名单草稿').click()
        page.get_by_role('button', name='名单 #1 · 1 组').click()
        expect(page.get_by_text('已恢复加密名单草稿', exact=True)).to_be_visible()
        editor = page.locator('.personal-copy')
        expect(editor.locator('input')).to_have_value('First edited')
        expect(editor.locator('textarea')).to_have_value(FIRST_COPY + ' First edit.')
        button('下一封').click()
        expect(editor.locator('input')).to_have_value('Second edited')
        expect(editor.locator('textarea')).to_have_value(SECOND_COPY + ' Second edit.')
        expect(button('预览并审核邮件')).to_be_disabled()
        snapshot('resumed')
        assert server.ai_calls == 2 and server.previews == 1 and not server.violations, server.violations
        print(width, 'passed: AI options only, local names, separate edits, approval reset, two-copy preview, list isolation, fresh-context restore, no dispatch')
    except Exception:
        if folder:
            page.screenshot(path=folder / f'personal-failure-{width}.png')
        print(server.violations, page.locator('body').inner_text()[-650:])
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
