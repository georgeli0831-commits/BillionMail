"""Offline Amanda A/B flow. Intercept every URL and never accept any dispatch."""
from argparse import ArgumentParser
from datetime import datetime, timedelta, timezone
from pathlib import Path
from runpy import run_path

from playwright.sync_api import expect, sync_playwright

journey = run_path(str(Path(__file__).with_name('mail-journey-browser.py')))
addresses = journey['addresses'][:3]
names = ['Alice', 'Lake', 'your team']
companies = ['Bridge', 'Lake', 'your team']
greetings = ['Dear Alice,', 'Dear Lake,', 'Hello,']


class ExperimentFixture(journey['Rehearsal']):
    def mail(self, action, inp):
        if action == 'status':
            return dict(super().mail(action, inp), directmail_from='amanda@dm.okwhiptrade.com')
        if action != 'preview':
            return super().mail(action, inp)
        assert inp['batch_reviewed'] and inp['review_id'] == 1 and not inp.get('tracking')
        assert inp['recipients'] == addresses
        assert sorted(inp['variants']) == ['A', 'B', 'C']
        assert len(inp['personalized']) == 3
        for i, (label, row) in enumerate(zip(inp['variants'], inp['personalized'])):
            subject = 'Test for ' + names[i] if label == 'B' else 'For ' + companies[i]
            body = greetings[i] + ('\n\nNew menu.' if label == 'C' else '\n\nOriginal.')
            assert row == dict(recipient=addresses[i], subject=subject, body=body), row
        if self.previews >= 1:
            assert inp['channel'] == 'directmail'
            assert inp['stop_at'] == inp['send_at'] + 1800
        else:
            assert 'channel' not in inp and 'stop_at' not in inp
        self.previews += 1
        reply = self.mail('status', dict(review_id=1))
        reply.update({key: val for key, val in inp.items() if key != 'batch_reviewed'})
        if inp.get('channel'):
            reply.update(enabled=False, block_reason='DirectMail 尚未配置完成，当前只能预览。不会改用其他邮箱发送。')
        if self.previews == 3:
            reply.update(directmail_ready=True, missing_subscriptions=[1], block_reason='下列邮箱尚无订阅记录。')
        return dict(reply, footer='For culinary use only · 21+\nDo not inhale. Reply unsubscribe.',
                    expires_at=self.now + 600, fingerprint=str(self.now + 600) + '.' + 'c' * 64)


def exercise(browser, device, width, args):
    server = ExperimentFixture(args.dist.resolve())
    context = browser.new_context(**device, service_workers='block')
    context.route('**/*', server.intercept)
    context.route_web_socket('**/*', lambda socket: socket.close())
    page = context.new_page()
    page.set_default_timeout(7500)
    page.on('pageerror', lambda e: server.violations.append(str(e)[:140]))
    page.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    experiment = page.locator('.experiment')

    def button(label):
        return page.get_by_role('button', name=label, exact=True)

    def snap(name):
        assert not server.violations, server.violations
        experiment.scroll_into_view_if_needed()
        assert experiment.evaluate('el => el.scrollWidth <= el.clientWidth + 1 && document.body.scrollWidth <= innerWidth + 1'), name
        page.screenshot(path=args.screenshots / f'experiment-{name}-{width}.png', animations='disabled', scale='css')

    try:
        page.goto(journey['origin'] + '/market?mode=amanda')
        lines = ['Email,Contact,Company', 'p0@example.invalid,Alice,Bridge',
                 'p1@example.invalid,,Lake', 'p2@example.invalid,,']
        sheet = page.locator('.sheet-picker:visible')
        sheet.locator('input[type=file]').set_input_files(
            dict(name='example.csv', mimeType='text/csv', buffer='\n'.join(lines).encode()))
        button('全选本次导入（3）').click()
        page.get_by_label('Amanda 邮件主题', exact=True).fill('For 【公司】')
        page.get_by_label('Amanda 纯文本正文', exact=True).fill('Dear 【联系人】,\n\nOriginal.')
        button('保存草稿').click()
        expect(page.locator('.save-note')).to_contain_text('共用草稿已保存')
        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 3 人', exact=True)).to_be_visible()
        expect(page.locator('.save-note')).to_contain_text('名单草稿已加密保存')
        editor = page.locator('.personal-copy')
        entry = button('试试不同标题或正文')
        editor.locator('input').fill('Manual correction')
        expect(entry).to_be_disabled()
        expect(editor.locator('input')).to_have_value('Manual correction')
        button('恢复共用文案').click()
        entry.click()
        expect(editor).to_be_hidden()
        expect(button('4 版')).to_be_disabled()
        button('3 版').click()
        expect(button('预览并审核邮件')).to_be_disabled()
        first = experiment.locator('fieldset').first
        first.locator('input').fill('Act now!!! Your revenue will double in just a few weeks')
        experiment.locator('fieldset').last.locator('textarea').fill('Dear 【联系人】,\n\nNew menu.')
        button('随机分配并查看').click()
        expect(experiment).to_contain_text('减少催促性措辞')
        expect(experiment.locator('.model-findings')).to_contain_text('疑似过度承诺')
        expect(experiment.locator('.model-findings')).to_contain_text('相似的模拟例句')
        snap('risk')
        button('修改分版文案').click()
        first.locator('input').fill('Test for ')
        first.get_by_text('【联系人】', exact=True).click()
        expect(first.locator('input')).to_have_value('Test for 【联系人】')
        snap('editor')
        button('随机分配并查看').click()
        expect(experiment).to_contain_text('A 版 1 人 · B 版 1 人 · C 版 1 人')
        check = page.locator('.n-checkbox', has_text='我已核对本批')
        check.click()
        before = experiment.locator('option').all_inner_texts()
        button('重新分配').click()
        expect(check).to_have_attribute('aria-checked', 'false')
        assert before != experiment.locator('option').all_inner_texts()
        snap('assigned')
        check.click()
        button('预览并审核邮件').click()
        expect(page.locator('.personal-review article')).to_have_count(3)
        expect(experiment).to_contain_text('已检查预览页脚')
        button('返回修改').click()
        expect(button('预览并审核邮件')).to_be_disabled()
        expect(experiment).to_contain_text('A 版 1 人 · B 版 1 人 · C 版 1 人')
        page.get_by_label('DirectMail 订阅邮件', exact=True).check()
        info = page.get_by_text('DirectMail 尚未配置完成。可以写信和预览，暂不能发送。', exact=True)
        expect(info).to_be_visible()
        info.evaluate("el=>el.scrollIntoView({block:'center'})")
        page.screenshot(path=args.screenshots / f'directmail-{width}.png', animations='disabled', scale='css')
        page.get_by_label('定时发送', exact=True).check()
        date = (datetime.now(timezone.utc) + timedelta(days=2)).date().isoformat()
        page.get_by_label('发送日期', exact=True).fill(date)
        page.get_by_label('发送时刻', exact=True).fill('23:45')
        page.get_by_label('截止时刻', exact=True).fill('23:30')
        expect(page.get_by_text('截止于 ', exact=False).first).to_contain_text('23:30')
        page.get_by_label('截止时刻', exact=True).fill('23:45')
        expect(page.get_by_text('截止时刻需晚于发送时刻。').first).to_be_visible()
        page.get_by_label('截止时刻', exact=True).fill('00:15')
        check.click()
        button('预览并审核邮件').click()
        expect(page.get_by_text('DirectMail 订阅邮件 · 发件人', exact=False)).to_contain_text('amanda@dm.okwhiptrade.com')
        expect(page.get_by_text('当前只能预览。', exact=False)).to_be_visible()
        expect(button('审核通过，进入发送确认')).to_be_disabled()
        page.locator('.review-start').evaluate("el=>el.scrollIntoView({block:'center'})")
        assert page.evaluate('document.body.scrollWidth <= innerWidth + 1')
        page.screenshot(path=args.screenshots / f'cutoff-{width}.png', animations='disabled', scale='css')
        button('返回修改').click()
        check.click()
        button('预览并审核邮件').click()
        page.get_by_text('查看未订阅邮箱（1）', exact=True).click()
        expect(page.locator('details[open] li', has_text=addresses[1]).first).to_be_visible()
        button('只保留已订阅的 2 人').click()
        expect(page.get_by_text('本次已选 2 人', exact=True)).to_be_visible()
        expect(button('预览并审核邮件')).to_be_disabled()
        expect(entry).to_be_visible()
        expect(editor.locator('input')).to_have_value('For Bridge')
        expect(editor.locator('textarea')).to_have_value('Dear Alice,\n\nOriginal.')
        assert not server.violations and server.previews == 3, server.violations
        print(width, 'OK: manual edit retained, risk detection, merge, reroll, preview, return, DirectMail hold, overnight cutoff, reselect subscribers, no dispatch')
    except Exception:
        print(server.violations, page.locator('body').inner_text()[-1400:], flush=True)
        raise
    finally:
        context.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Assertions required')
    parser = ArgumentParser()
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', required=True, type=Path)
    args = parser.parse_args()
    args.screenshots.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        try:
            for width, name in [(1280, None), (768, 'iPad Mini'), (375, 'iPhone X')]:
                device = dict(pw.devices[name]) if name else {}
                device['viewport'] = dict(width=width, height=970 if width > 400 else 812)
                exercise(browser, device, width, args)
        finally:
            browser.close()
