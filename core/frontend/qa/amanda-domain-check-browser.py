"""Run against the local bundle with every request intercepted. No live DNS or mail."""
from argparse import ArgumentParser
from pathlib import Path
from runpy import run_path

from playwright.sync_api import expect, sync_playwright

journey = run_path(str(Path(__file__).with_name('mail-journey-browser.py')))
routes = dict(zip(['a.invalid', 'b.invalid', 'c.invalid', 'd.invalid', 'e.invalid'],
                  ['mx', 'unknown', 'no_mail', 'no_route', 'fallback']))


class CheckFixture(journey['Rehearsal']):
    checks = 0

    def mail(self, action, inp):
        if action != 'domain_check':
            return super().mail(action, inp)
        self.checks += 1
        assert inp == dict(domains=list(routes))
        return dict(rows=[dict(domain=domain, status=status) for domain, status in routes.items()])


def exercise(browser, device, width, args):
    server = CheckFixture(args.dist.resolve())
    context = browser.new_context(**device, service_workers='block')
    context.route('**/*', server.intercept)
    context.route_web_socket('**/*', lambda sock: sock.close())
    page = context.new_page()
    page.set_default_timeout(8000)
    page.on('pageerror', lambda err: server.violations.append(str(err)[:120]))
    page.add_init_script("""localStorage.setItem('UserStore',JSON.stringify({login:{
        token:'synthetic-fixture',expire:Date.now()+900000}}))""")
    try:
        page.goto(journey['origin'] + '/market?mode=amanda')
        sheet = page.locator('.sheet-picker:visible')
        lines = ['Email,Contact,Company'] + [
            f'p{i}@{domain},Sample,Kitchen' for i, domain in enumerate([*routes, 'c.invalid'])]
        sheet.locator('input[type=file]').set_input_files(
            dict(name='test.csv', mimeType='text/csv', buffer='\n'.join(lines).encode()))
        sheet.get_by_text('全选本次导入（6）', exact=True).click()
        check = sheet.locator('.mail-check')
        expect(check).to_contain_text('检查所选邮箱（6）')
        assert server.checks == 0
        check.get_by_text('检查所选邮箱（6）', exact=True).click()
        expect(check).to_contain_text('疑似无效 3 人')
        expect(check).to_contain_text('无法确认 2 人')
        expect(check.locator('li')).to_have_count(5)
        check.scroll_into_view_if_needed()
        assert check.evaluate('el => el.scrollWidth <= el.clientWidth + 1 && document.body.scrollWidth <= innerWidth + 1')
        page.screenshot(path=args.screenshots / f'domain-check-{width}.png', animations='disabled', scale='css')
        check.locator('li', has_text='p2@c.invalid').get_by_text('取消勾选', exact=True).click()
        check.get_by_text('取消勾选疑似无效的 2 人', exact=True).click()
        expect(check).to_contain_text('重新检查（3）')
        expect(check).to_contain_text('疑似无效 0 人')
        expect(check).to_contain_text('p1@b.invalid')
        expect(check).to_contain_text('p4@e.invalid')
        check.get_by_text('保留当前选择', exact=True).click()
        expect(check).to_contain_text('检查所选邮箱（3）')
        assert server.checks == 1 and not server.saved and not server.writes
        assert not server.violations, server.violations
        print(width, 'passed: selected six, queried five domains, removed 1+2, kept three, no submission')
    except Exception:
        print(server.violations, page.locator('body').inner_text()[:1700])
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
