"""Exercise a saved layout in Amanda. All network traffic is intercepted, including media."""
import argparse
import base64
import json
import subprocess
from pathlib import Path
from runpy import run_path

from playwright.sync_api import expect, sync_playwright


journey = run_path(str(Path(__file__).with_name('mail-journey-browser.py')))
origin = journey['origin']
linked = origin + '/market?mode=amanda&design=82'
poster = 'https://media.example.com/cover.gif'
movie = 'https://media.example.com/watch'
chat = 'https://wa.me/12025550123?text=Sample%20request'
gif = 'R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=='
design = dict(theme='forest', blocks=[
    dict(kind='heading', text='A note from OK Whip'),
    dict(kind='letter'),
    dict(kind='gif', src='data:image/gif;base64,' + gif, text='Example animation'),
    dict(kind='video', src=poster, href=movie, text='Watch the video'),
    dict(kind='whatsapp', href=chat, text='Contact on WhatsApp'),
])


def saved_template():
    script = """
    import { serialize } from './src/views/mail-design/design.ts'
    import fs from 'node:fs'
    const design = JSON.parse(fs.readFileSync(0, 'utf8'))
    const value = {design, subject: 'For {{company}} today', body: 'Dear {{contact}},\\n\\nHere is the guide.'}
    process.stdout.write(JSON.stringify(serialize(value)))
    """
    payload = subprocess.check_output(['node', '--input-type=module', '-e', script],
                                      cwd=Path(__file__).resolve().parents[1],
                                      input=json.dumps(design).encode())
    return dict(id=82, temp_name='Exhibition', **json.loads(payload))


class DesignFixture(journey['Rehearsal']):
    media_requests = 0
    tamper = False

    def draft_result(self, inp):
        if inp['action'] == 'get':
            return super().draft_result(inp)
        assert inp['channel'] == 'amanda' and inp.pop('design') == design
        self.drafts['amanda'].pop('design', None)
        row = super().draft_result(inp)
        row['design'] = design
        return row

    def batch_result(self, inp):
        if inp['action'] != 'save':
            return super().batch_result(inp)
        saved = inp['draft'].pop('design', None)
        assert saved is None or saved == design
        reply = super().batch_result(inp)
        if saved:
            self.batches[(1,)]['draft']['design'] = saved
        return reply

    def mail(self, action, inp):
        if action == 'preview':
            assert inp.get('design') == design
            # Reuse the journey checks for each exact personalized letter.
            row = super().mail(action, inp)
            if self.tamper:
                row['design']['blocks'][-1]['href'] = 'https://wa.me/12025550124'
            return row
        return super().mail(action, inp)

    def intercept(self, route):
        req = route.request
        if req.url == linked and req.method == 'GET':
            raw = (self.root / 'index.html').read_bytes().replace(
                b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
            return route.fulfill(body=raw, content_type='text/html')
        if req.url == origin + '/api/email_template/all' and req.method == 'GET':
            return route.fulfill(json=dict(code=0, success=True, data=[self.template]))
        if req.url == poster and req.method == 'GET':
            self.media_requests += 1
            assert not req.headers.get('referer') and not req.headers.get('authorization')
            return route.fulfill(body=base64.b64decode(gif), content_type='image/gif')
        return super().intercept(route)


def exercise(browser, device, width, root, folder, template):
    server = DesignFixture(root)
    server.template = template

    def fresh():
        ctx = browser.new_context(**device, service_workers='block')
        ctx.route('**/*', server.intercept)
        ctx.route_web_socket('**/*', lambda socket: socket.close())
        tab = ctx.new_page()
        tab.set_default_timeout(9000)
        tab.on('pageerror', lambda err: server.violations.append(str(err)[:140]))
        tab.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
            token:'synthetic-fixture',expire:Date.now()+900000}}))""")
        return ctx, tab

    def snap(name):
        assert not server.violations, server.violations
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth + 1'), name
        page.screenshot(path=folder / f'{name}-{width}.png', animations='disabled', scale='css')

    def button(name):
        return page.get_by_role('button', name=name, exact=True)

    def check():
        page.locator('.n-checkbox', has_text='我已核对本批').click()
        button('预览并审核邮件').click()

    context, page = fresh()
    try:
        page.goto(linked)
        expect(page.get_by_label('选择已有邮件模板')).to_have_value('82')
        expect(page.get_by_label('Amanda 邮件主题')).to_have_value('')
        expect(page.locator('.template-picker')).to_contain_text('Contact on WhatsApp')
        assert not server.writes and not server.media_requests
        snap('offered')
        sheet = page.locator('.sheet-picker:visible')
        lines = ['Email,Contact,Company'] + [','.join((email, *who)) for email, who in
                                            zip(journey['addresses'][:3], journey['people'][:3])]
        sheet.locator('input[type=file]').set_input_files(
            dict(name='example.csv', mimeType='text/csv', buffer='\n'.join(lines).encode()))
        button('预览 ' + journey['addresses'][0]).click()
        modal = page.locator('.recipient-sample')
        expect(modal).to_contain_text('模板预览，尚未套用')
        expect(modal).to_contain_text('Dear Alice,')
        expect(modal).to_contain_text('For Bridge today')
        expect(modal).to_contain_text('Contact on WhatsApp')
        expect(modal).to_contain_text(chat)
        expect(button('显示图片')).to_be_visible()
        expect(modal.locator('img[alt="Watch the video"]')).to_have_count(0)
        # Naive UI locks the root and adds a scrollbar margin on WebKit.
        # Check the actual body and modal content during this lock.
        assert modal.evaluate("""el => {
            const rect = el.getBoundingClientRect()
            return rect.left >= 0 && rect.right <= innerWidth + 1 &&
                el.scrollWidth <= el.clientWidth + 1 && document.body.scrollWidth <= innerWidth + 1
        }""")
        page.screenshot(path=folder / f'template-before-apply-{width}.png', animations='disabled', scale='css')
        assert not server.writes and not server.media_requests
        button('关闭预览').click()
        expect(modal).to_be_hidden()
        expect(page.get_by_label('Amanda 邮件主题')).to_have_value('')
        button('使用这份模板').click()
        button('保存草稿').click()
        expect(page.locator('.compose-draft:visible')).to_contain_text('草稿已保存')
        assert server.drafts['amanda']['design'] == design
        button('全选本次导入（3）').click()
        button('核对并保存所选名单').click()
        expect(page.get_by_text('本次已选 3 人', exact=True)).to_be_visible()
        expect(page.locator('.personal-copy input')).to_have_value('For Bridge today')
        button('下一封').click()
        page.locator('.personal-copy input').fill('Lake only')
        server.tamper = True
        check()
        expect(page.get_by_text('预览失败', exact=False)).to_be_visible()
        expect(button('审核通过，进入发送确认')).to_have_count(0)
        server.tamper = False
        button('预览并审核邮件').click()
        review = page.get_by_label('图文邮件预览')
        expect(review).to_contain_text('Dear Alice,')
        expect(review.locator('.review-links')).to_contain_text(chat)
        expect(review.locator('.review-links')).not_to_contain_text('data:image')
        expect(review.locator('a.whatsapp')).to_have_attribute('href', chat)
        expect(review.locator('a.video')).to_have_attribute('href', movie)
        expect(review.locator('a.whatsapp')).to_have_attribute('rel', 'noopener noreferrer')
        expect(page.locator('.personal-review article')).to_have_count(3)
        expect(button('审核通过，进入发送确认')).to_be_disabled()
        assert not server.media_requests
        review.locator('a.whatsapp').evaluate('(el) => el.scrollIntoView({block: "center"})')
        snap('rich-review')
        button('显示图片').click()
        cover = review.locator('img[alt="Watch the video"]')
        expect(cover).to_be_visible()
        cover.evaluate('(el) => el.decode()')
        assert server.media_requests == 1
        button('返回修改').click()
        expect(button('预览并审核邮件')).to_be_disabled()
        assert server.batches[(1,)]['draft']['design'] == design
        context.close()
        context, page = fresh()
        page.goto(origin + '/market?mode=amanda')
        expect(page.locator('.applied-layout')).to_be_visible()
        button('查看最近的名单草稿').click()
        page.get_by_role('button', name='名单 #1 · 1 组').click()
        expect(page.get_by_text('已恢复加密名单草稿', exact=True)).to_be_visible()
        expect(page.locator('.applied-layout')).to_be_visible()
        button('下一封').click()
        expect(page.locator('.personal-copy input')).to_have_value('Lake only')
        expect(button('预览并审核邮件')).to_be_disabled()
        page.locator('.n-checkbox', has_text='我已核对本批').click()
        expect(button('预览并审核邮件')).to_be_enabled()
        button('移除排版').click()
        expect(button('预览并审核邮件')).to_be_disabled()
        expect(page.locator('.personal-copy input')).to_have_value('Lake only')
        expect(page.get_by_text('名单草稿已加密保存', exact=True)).to_be_visible()
        assert 'design' not in server.batches[(1,)]['draft']
        assert server.drafts['amanda']['design'] == design
        assert server.previews == 2 and server.media_requests == 1 and not server.violations
        print(width, 'passed, linked design, 3 recipients, tamper blocked, mock media, fresh draft, removal, 0 sends')
    except Exception:
        print(server.violations, page.locator('body').inner_text()[-1000:])
        raise
    finally:
        context.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Assertions required')
    parser = argparse.ArgumentParser()
    parser.add_argument('dist', type=Path)
    parser.add_argument('--screenshots', required=True, type=Path)
    parser.add_argument('--engine', choices=('chromium', 'webkit'), default='chromium')
    args = parser.parse_args()
    args.screenshots.mkdir(parents=True, exist_ok=True)
    template = saved_template()
    with sync_playwright() as pw:
        browser = getattr(pw, args.engine).launch()
        try:
            for width, device in [(1280, None), (768, 'iPad Mini'), (375, 'iPhone X')]:
                preset = dict(pw.devices[device]) if device else {}
                preset['viewport'] = dict(width=width, height=970 if width > 400 else 812)
                exercise(browser, preset, width, args.dist.resolve(), args.screenshots, template)
        finally:
            browser.close()
