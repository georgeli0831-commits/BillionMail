"""Serve a built UI on loopback and verify the real POST headers with Playwright.

Run with DIST and --engine webkit or --engine chromium. Use --baseline only
with the pre-fix build to reproduce the WebKit null Origin and compare Chrome.
"""
import argparse
from collections import Counter
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import mimetypes
from pathlib import Path
import re
import runpy
from threading import Thread
from time import sleep
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


# Reuse the synthetic UI responses, never its Playwright route interception.
quick = runpy.run_path(str(Path(__file__).with_name('mail-quick-browser.py')))
BASE = quick['BASE']
READS = {
    'inbox': {'action': 'status'},  # sidebar badge
    'status': {'review_id': 0},
    'groups': {'action': 'shortcuts'},
    'compose_draft': {'action': 'get', 'channel': 'amanda'},
}
OLD_ERRORS = ('需要管理员登录后才能访问 Amanda。', '暂时无法读取常用分组。', '草稿未确认保存，请先保留文字并重试。')
RESTORE = '/api/okwhip/auth/workspace/restore'
LOGIN = '/login?console_to=%2Fmarket%3Fmode%3Damanda'


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, data=None, code=0, status=200, msg='fixture'):
        body = json.dumps(dict(code=code, success=code == 0, data=data, msg=msg)).encode()
        self.respond(status, body, 'application/json')

    def respond(self, status, body, mime):
        self.send_response(status)
        self.send_header('Content-Type', mime)
        self.send_header('Content-Length', str(len(body)))
        self.send_header('Cache-Control', 'no-store')
        self.send_header('Referrer-Policy', 'no-referrer')
        self.send_header('Content-Security-Policy', "connect-src 'self'")
        self.end_headers()
        self.wfile.write(body)

    def reject(self):
        self.server.errors.append((self.command, self.path))
        self.reply(code=403, status=403)

    def do_GET(self):
        path = urlsplit(self.path).path
        if self.path == LOGIN and self.server.case == 'expired':
            # Stop at the sign-in handoff. Never submit credentials.
            return self.respond(200, b'<title>Sign-in fixture</title>', 'text/html')
        if path == '/api/languages/get':
            return self.reply(dict(current_language='zh',
                                   available_languages=[dict(cn='简体中文', name='zh')]))
        if path == '/api/settings/get_version':
            return self.reply({'version': 'fixture'})
        if path == '/market':
            path = '/index.html'
        elif not path.startswith(('/static/', '/third-party/')) and path not in (
                '/favicon.ico', '/okwhip-mark.svg'):
            return self.reject()
        asset = (self.server.root / path.lstrip('/')).resolve()
        if not asset.is_relative_to(self.server.root) or not asset.is_file():
            return self.reject()
        if getattr(self.server, 'delay_entry', False) and path.startswith('/static/css/index.'):
            self.server.entry_styles += 1
            sleep(0.35)  # let WebKit evaluate deferred scripts before the theme CSS
        body = asset.read_bytes()
        if path == '/index.html':
            # WebKit upgrades loopback subresources to HTTPS. Keep the built
            # no-referrer policy intact and disable only this HTTPS upgrade.
            body = body.replace(b'<meta http-equiv="Content-Security-Policy" content="upgrade-insecure-requests" />', b'')
        self.respond(200, body, mimetypes.guess_type(asset.name)[0] or 'application/octet-stream')

    def do_POST(self):
        server = self.server
        try:
            data = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
            assert self.headers.get_content_type() == 'application/json'
            assert self.headers.get('X-Okwhip-Login') == '1'
            assert self.headers.get('Sec-Fetch-Site') in (None, 'same-origin')
            assert self.headers.get('Referer') in (None, server.origin + '/')
            if self.path == RESTORE:
                assert server.case in ('expired', 'restored') and data == {}
                assert 'Authorization' not in self.headers
                action = 'restore'
            else:
                action = self.path.removeprefix(BASE)
                assert self.path.startswith(BASE) and data == READS[action]
                token = 'synthetic-restored' if server.calls['restore'] else 'synthetic-fixture'
                assert self.headers.get('Authorization') == 'Bearer ' + token
        except (AssertionError, ValueError, KeyError, TypeError):
            return self.reject()

        origin = self.headers.get('Origin')
        server.calls[action] += 1
        server.origins.append((action, origin))
        if origin != server.origin:
            # healthAdmin returns an error envelope when abSameOriginJSON fails.
            return self.reply(code=403, msg='仅允许当前后台会话')
        if action == 'restore':
            if server.case == 'expired':
                return self.reply(code=401, status=401)
            return self.reply(dict(token='synthetic-restored', refreshToken='', ttl=3600))
        if server.case == 'retry' and action != 'inbox' and server.calls[action] == 1:
            return self.reply(code=503, status=503)
        if action == 'status' and server.calls[action] == 1:
            if server.case in ('expired', 'restored'):
                return self.reply(code=401, status=401)
            if server.case == 'denied':
                return self.reply(code=403, msg='仅允许当前后台会话')
        self.reply(server.fixture.mail(action, data))


def exercise(browser, device, root, case):
    with ThreadingHTTPServer(('127.0.0.1', 0), Handler) as server:
        server.origin = 'http://127.0.0.1:%d' % server.server_port
        server.root = root
        server.case = case
        server.fixture = quick['Fixture'](root)
        server.entry_styles = 0
        server.delay_entry = case == 'expired'
        server.calls = Counter()
        server.errors, server.origins = [], []
        context = browser.new_context(**device, service_workers='block')

        def block(route):
            server.errors.append(('unexpected destination', urlsplit(route.request.url).netloc))
            route.abort()

        def block_socket(socket):
            server.errors.append('unexpected WebSocket')
            socket.close()

        # Local requests go through the browser network stack unchanged.
        context.route(re.compile(r'^(?!' + re.escape(server.origin) + r'/)'), block)
        context.route_web_socket('**/*', block_socket)
        page = context.new_page()
        page.on('pageerror', lambda error: server.errors.append(str(error)[:120]))
        page.add_init_script("""if(location.pathname === '/market')
            localStorage.setItem('UserStore', JSON.stringify({login:{
            token:'synthetic-fixture', expire:Date.now()+900000}}))""")
        Thread(target=server.serve_forever, args=(0.05,), daemon=True).start()
        engine = browser.browser_type.name
        try:
            page.goto(server.origin + '/market?mode=amanda')
            null_origin = case == 'baseline' and engine == 'webkit'
            expected = Counter(READS.keys())
            if null_origin:
                for message in OLD_ERRORS:
                    expect(page.get_by_text(message, exact=True)).to_be_visible()
            else:
                if case == 'denied':
                    expect(page.get_by_text('暂时无法打开邮件', exact=True)).to_be_visible()
                    expect(page.get_by_role('button', name='重新登录')).to_have_count(0)
                    assert server.calls == Counter(inbox=1, status=1)
                    page.get_by_role('button', name='再试一次').click()
                if case == 'expired':
                    expect(page.get_by_text('登录已过期', exact=True)).to_be_visible()
                    expect(page.locator('.compose-draft, .quick-groups')).to_have_count(0)
                    assert server.entry_styles == 1
                    sign_in = page.get_by_role('button', name='重新登录')
                    expect(sign_in).to_be_in_viewport()
                    # An invisible white-on-white button still passes click checks.
                    expect(sign_in).to_have_css('background-color', 'rgb(32, 165, 58)')
                    sign_in.click()
                    page.wait_for_url(server.origin + LOGIN, timeout=5000)
                    assert not page.evaluate("JSON.parse(localStorage.getItem('UserStore'))?.login?.token")
                    expected = Counter(inbox=1, status=1, restore=1)
                else:
                    expect(page.locator('.quick-list:visible button span')).to_have_text(quick['NAMES'])
                    expect(page.locator('.compose-draft:visible')).to_contain_text('草稿自动保存')
                    expect(page.locator('.amanda')).to_contain_text('剩余 50 封')
                    if case in ('retry', 'denied', 'restored'):
                        expected['status'] += 1
                    if case == 'retry':
                        expected.update(['groups', 'compose_draft'])
                    if case == 'restored':
                        expected['restore'] += 1
                        expected['inbox'] += 1  # sidebar refreshes on session change
                for message in OLD_ERRORS:
                    expect(page.get_by_text(message, exact=True)).to_have_count(0)
            assert server.calls == expected, server.calls
            if case != 'baseline':
                order = [action for action, _ in server.origins if action != 'inbox']
                gate = ['status'] + ['restore'] * expected['restore'] + ['status'] * (expected['status'] - 1)
                assert order[:len(gate)] == gate, order
            assert all(value == ('null' if null_origin else server.origin)
                       for _, value in server.origins)
            assert not server.errors, server.errors
            print(engine, case, 'passed', server.origins, flush=True)
        except Exception:
            print(engine, case, 'failed', server.origins, server.errors,
                  page.locator('body').inner_text()[:950], flush=True)
            raise
        finally:
            context.close()
            server.shutdown()


if __name__ == '__main__':
    if not __debug__:
        raise SystemExit('Run without -O: assertions are required')
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('dist', type=Path)
    parser.add_argument('--engine', choices=('webkit', 'chromium'), required=True)
    parser.add_argument('--baseline', action='store_true')
    args = parser.parse_args()
    cases = ['baseline'] if args.baseline else ['open', 'retry', 'expired', 'restored', 'denied']
    with sync_playwright() as pw:
        browser = getattr(pw, args.engine).launch()
        try:
            for scenario in cases:
                exercise(browser, pw.devices['iPad Mini'], args.dist.resolve(), scenario)
        finally:
            browser.close()
