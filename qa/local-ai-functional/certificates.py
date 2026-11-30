"""Ephemeral synthetic TLS trust, separate from user and SSH credentials."""
import os
import subprocess
from pathlib import Path

HOSTS = ('api.openai.com', 'api.deepseek.com', 'dashscope.aliyuncs.com',
         'api.anthropic.com', 'api.search.brave.com', 'qa-supplier.example.org',
         'google.serper.dev', 'api.tavily.com', 'api.exa.ai', 'api.hunter.io')


def generate(path):
    path.mkdir(mode=0o700)
    previous = os.umask(0o077)
    try:
        (path / 'ca.cnf').write_text('[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ext\n[dn]\nCN=QA isolated synthetic CA\n[ext]\nbasicConstraints=critical,CA:TRUE,pathlen:0\nkeyUsage=critical,keyCertSign,cRLSign\nsubjectKeyIdentifier=hash\n')
        config = path / 'leaf.cnf'
        config.write_text('[req]\nprompt=no\ndistinguished_name=dn\n[dn]\nCN=QA isolated synthetic providers\n[ext]\nsubjectAltName=' + ','.join('DNS:' + host for host in HOSTS) + '\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid,issuer\n')
        commands = [
            ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '2', '-config', 'ca.cnf', '-extensions', 'ext', '-keyout', 'ca.key', '-out', 'ca.pem'],
            ['req', '-newkey', 'rsa:2048', '-nodes', '-config', 'leaf.cnf', '-keyout', 'provider.key', '-out', 'provider.csr'],
            ['x509', '-req', '-in', 'provider.csr', '-CA', 'ca.pem', '-CAkey', 'ca.key', '-CAcreateserial', '-days', '2', '-extfile', 'leaf.cnf', '-extensions', 'ext', '-out', 'provider.pem'],
        ]
        for command in commands:
            subprocess.run(['/usr/bin/openssl', *command], cwd=path, check=True, capture_output=True)
        for file in path.iterdir():
            file.chmod(0o600)
    finally:
        os.umask(previous)
