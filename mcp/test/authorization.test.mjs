import assert from 'node:assert/strict';
import { chmodSync, linkSync, mkdtempSync, realpathSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import test from 'node:test';
import { authorizationFromEnvironment } from '../dist/authorization.js';
import { readPrivateFile } from '../dist/private-file.js';

function fixture(t) {
  const directory = mkdtempSync(path.join(realpathSync(tmpdir()), 'mcp-private-fixture-'));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const file = path.join(directory, 'token');
  writeFileSync(file, 'synthetic-search-token\n', { mode: 0o600 });
  return { directory, file };
}

test('private token file stays out of environment and is re-read after owner rotation', t => {
  const { file } = fixture(t);
  const auth = authorizationFromEnvironment({ BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE: file });
  assert.equal(auth(), 'Bearer synthetic-search-token');
  writeFileSync(file, 'synthetic-rotated-token\r\n');
  assert.equal(auth(), 'Bearer synthetic-rotated-token');
});

test('legacy environment works; simultaneous credential sources are refused even for empty env token', t => {
  const { file } = fixture(t);
  assert.equal(authorizationFromEnvironment({ BILLIONMAIL_OKWHIP_MCP_TOKEN: 'synthetic-legacy-token' })(), 'Bearer synthetic-legacy-token');
  assert.equal(authorizationFromEnvironment({})(), '');
  for (const value of ['', 'synthetic-legacy-token']) assert.throws(() => authorizationFromEnvironment({ BILLIONMAIL_OKWHIP_MCP_TOKEN: value, BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE: file }), /Conflicting/);
});

test('token files reject broad modes, symlinks, hardlinks, wrong owner and directories', t => {
  const { file, directory } = fixture(t);
  chmodSync(file, 0o644);
  assert.throws(() => readPrivateFile(file, 514), /refused/);
  chmodSync(file, 0o600);
  const alias = path.join(directory, 'alias');
  symlinkSync(file, alias);
  assert.throws(() => readPrivateFile(alias, 514), /refused/);
  const linked = path.join(directory, 'linked');
  linkSync(file, linked);
  assert.throws(() => readPrivateFile(file, 514), /refused/);
  rmSync(linked);
  const original = process.getuid;
  try { process.getuid = () => original() + 1; assert.throws(() => readPrivateFile(file, 514), /refused/); }
  finally { process.getuid = original; }
  assert.throws(() => readPrivateFile(directory, 514), /refused/);
});

test('symlinked parent and FIFO cannot bypass no-follow or block a credential read', t => {
  const { file, directory } = fixture(t);
  const parent = path.join(directory, 'parent');
  symlinkSync(directory, parent);
  assert.throws(() => readPrivateFile(path.join(parent, 'token'), 514), /refused/);
  const fifo = path.join(directory, 'fifo');
  const created = spawnSync('mkfifo', [fifo]);
  assert.equal(created.status, 0);
  const started = Date.now();
  assert.throws(() => readPrivateFile(fifo, 514), /refused/);
  assert.ok(Date.now() - started < 500);
  assert.ok(readPrivateFile(file, 514).length > 0);
});

test('bounded token format rejects empty, oversized, whitespace and header injection without disclosure', t => {
  const { file } = fixture(t);
  for (const value of ['', 'x'.repeat(513), 'synthetic-secret\nAuthorization: other', ' synthetic-secret', 'synthetic-secret\n\n']) {
    writeFileSync(file, value);
    assert.throws(() => authorizationFromEnvironment({ BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE: file }), error => !String(error).includes('synthetic-secret'));
  }
});
