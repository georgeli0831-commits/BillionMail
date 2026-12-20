"""Run on the compiled frontend. No outbound mail, model, media or chat requests."""
import argparse
import base64
import json
import re
from pathlib import Path
from runpy import run_path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

fixture = run_path(str(Path(__file__).with_name('mail-journey-browser.py')))
origin = fixture['origin']
gif = base64.b64decode('R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==')
photo = base64.b64decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=')
movie = 'https://example.com/demo.mp4'
chat = 'https://wa.me/12025550123?text=Sample%20%26%20pricing'


class Studio(fixture['Rehearsal']):
    row = None
    saves = 0

    def intercept(self, route):
        req = route.request
        path = urlsplit(req.url).path

        def ok(data):
            return route.fulfill(json=dict(success=True, code=0, data=data, msg='OK'))

        try:
            # WebKit also reports reads of its own in-memory object URLs.
            if req.url.startswith('blob:'+origin+'/') and req.resource_type=='image':
                return route.continue_()
            if req.url.startswith('https://okwhipwholesale.com/images/'):
                assert not req.headers.get('authorization') and not req.headers.get('referer')
                if args.photos:
                    local = (args.photos / path.removeprefix('/images/')).resolve()
                    assert local.is_relative_to(args.photos.resolve()) and local.is_file()
                    return route.fulfill(body=local.read_bytes(),content_type='image/webp')
                return route.fulfill(body=gif, content_type='image/gif')
            if req.url.startswith(origin + '/mail-design'):
                assert req.method == 'GET'
                raw = (self.root / 'index.html').read_bytes().replace(
                    b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
                return route.fulfill(body=raw, content_type='text/html')
            if req.url == origin + '/api/email_template/all':
                assert req.method == 'GET'
                return ok([self.row] if self.row else [])
            if req.url in [origin+'/api/email_template/'+s for s in ['create','update']]:
                assert req.method == 'POST'
                row = req.post_data_json
                assert row.get('id', 89) == 89 and row['add_type'] == 1
                assert row['temp_name'] == 'Demo'
                assert path.endswith('/update' if self.saves else '/create')
                content = json.loads(row['drag_data'])
                blocks = content['design']['blocks']
                assert content['okwhip_layout'] == 1 and content['body'].startswith('Dear {{contact}}')
                assert chat in row['html_content'] and movie in row['html_content']
                assert any(b.get('href') == chat for b in blocks)
                assert any(b['kind'] == 'image' and b['src'].startswith('data:image/jpeg;') for b in blocks)
                assert any(b['kind'] == 'gif' and b['src'].startswith('data:image/gif;') for b in blocks)
                self.row = {**row,'id':89}
                self.saves += 1
                return ok({'id':89})
            return super().intercept(route)
        except Exception as e:
            self.violations.append((path,repr(e)[:120]))
            return route.abort()


def exercise(browser, preset, width):
    ctx = browser.new_context(**preset, service_workers='block')
    server = Studio(args.dist.resolve())
    ctx.route('**/*', server.intercept)
    ctx.route_web_socket('**/*', lambda ws:(server.violations.append('socket'),ws.close()))
    p = ctx.new_page()
    p.set_default_timeout(6500)
    p.on('pageerror', lambda err:server.violations.append(str(err)[:140]))
    p.add_init_script("""localStorage.setItem('UserStore', JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    p.on('dialog', lambda dialog:dialog.accept())
    def button(name):
        return p.get_by_role('button',name=name,exact=True)

    def snap(tag):
        assert p.evaluate("""()=> document.documentElement.scrollWidth<=innerWidth+1 &&
         Array.from(document.querySelectorAll('.mail-design-studio, .studio-area, .proof, .block-editor, .rich-letter-preview'))
            .every(el=>el.scrollWidth<=el.clientWidth+2)"""), 'horizontal overflow ' + tag
        p.screenshot(path=args.screenshots / f'{tag}-{width}.png',scale='css')

    def add(kind):
        p.locator('.pieces button').filter(has_text=kind).click()
        expect(p.locator('.active .block-name')).to_contain_text(kind)
    try:
        p.goto(origin+'/mail-design')
        for preset_name in ['产品图册','询价与样品','经销合作','展会跟进']:
            button(preset_name).click()
            expect(p.get_by_label('模板名称')).to_have_value(preset_name)
        snap('studio')
        p.get_by_label('模板名称').fill('Demo')
        p.locator('.part-tools').first.get_by_title('下移').click()
        expect(p.locator('.block-name').first).to_contain_text('大标题')
        if width == 1280:
            handle = p.locator('.grip').first
            target = p.locator('.grip').nth(1)
            handle.drag_to(target)
            expect(p.locator('.block-name').first).to_contain_text('图片')
        button('编辑第1个图片' if width == 1280 else '编辑第2个图片').click()
        p.locator('input[type=file]').set_input_files(dict(name='pixel.png',mimeType='image/png',buffer=photo))
        expect(p.locator('.active .sheet-content img')).to_have_attribute('src',re.compile('^data:image/jpeg'))
        add('动图')
        p.locator('input[type=file]').set_input_files(dict(name='demo.gif',mimeType='image/gif',buffer=gif))
        expect(p.locator('.active .sheet-content img')).to_have_attribute('src',re.compile('^data:image/gif'))
        add('视频')
        p.get_by_label('视频播放网址').fill(movie)
        button('选择咖啡出品').click()
        add('WhatsApp')
        button('保存图文模板').click()
        expect(p.locator('.status')).to_contain_text('WhatsApp')
        assert not server.saves
        p.get_by_label('WhatsApp 号码').fill('+1 (202) 555-0123')
        p.get_by_label('客户点开后的预填消息').fill('Sample & pricing')
        expect(p.get_by_text('打开 WhatsApp 检查号码',exact=False)).to_have_attribute('href',chat)
        p.locator('.block-editor').scroll_into_view_if_needed()
        snap('contact')
        button('客户预览').first.click()
        expect(p.locator('.sample')).to_contain_text('Dear Alice,')
        expect(p.locator('.sample h2')).to_contain_text('Bridge')
        expect(p.locator('a.whatsapp')).to_have_attribute('href',chat)
        expect(p.locator('a.video')).to_have_attribute('href',movie)
        expect(p.locator('.sample a:has(img)')).to_have_attribute('href',movie)
        p.locator('a.whatsapp').scroll_into_view_if_needed()
        snap('proof')
        button('保存图文模板').click()
        expect(p.locator('.status')).to_contain_text('已保存')
        p.reload()
        p.get_by_label('打开已保存模板').select_option(value='89')
        expect(p.get_by_label('模板名称')).to_have_value('Demo')
        p.get_by_label('邮件标题',exact=True).fill('Updated for 【公司】')
        button('保存图文模板').click()
        expect(p.locator('.status')).to_contain_text('已保存')
        assert server.saves == 2 and server.row['subject']=='Updated for {{company}}'
        p.get_by_role('button',name='用这份模板写邮件').click()
        expect(p.get_by_label('选择已有邮件模板')).to_have_value('89')
        expect(p.locator('.template-picker .rich-letter-preview')).to_contain_text('Chat on WhatsApp')
        assert not server.violations,server.violations
        print(width,'passed: four designs, sort, local picture, GIF, video, WhatsApp, preview, save, reopen, update, Amanda. Zero live requests.',flush=True)
    except Exception:
        print(server.violations, p.locator('body').inner_text()[-450:],flush=True)
        p.screenshot(path=args.screenshots / f'failure-{width}.png',scale='css')
        raise
    finally:
        ctx.close()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Assertions required')
    parser = argparse.ArgumentParser()
    parser.add_argument('dist',type=Path)
    parser.add_argument('--screenshots',required=True,type=Path)
    parser.add_argument('--photos',type=Path)
    parser.add_argument('--engine',choices=('chromium','webkit'),default='chromium')
    args = parser.parse_args()
    args.screenshots.mkdir(parents=True,exist_ok=True)
    with sync_playwright() as pw:
        browser = getattr(pw,args.engine).launch()
        try:
            for width,device in [(1280,None),(768,'iPad Mini'),(375,'iPhone X')]:
                settings=dict(pw.devices[device]) if device else {}
                settings['viewport']=dict(width=width,height=970 if width>400 else 812)
                exercise(browser,settings,width)
        finally:
            browser.close()
