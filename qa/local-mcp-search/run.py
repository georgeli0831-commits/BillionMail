#!/usr/bin/env python3
"""One isolated real SDK/bridge/Go/PG/production-broker/TLS-fixture run."""
import sys
sys.dont_write_bytecode = True
import argparse
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess

HERE = Path(__file__).resolve().parent
from bridge_profile import create as bridge_profile
from verify import snapshot, audit, providers

NODE = '/opt/homebrew/opt/node@24/bin/node'


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--image', required=True)
    parser.add_argument('--source', required=True)
    parser.add_argument('--core-image-source', required=True)
    parser.add_argument('--source-root', type=Path, default=HERE.parents[1])
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    REPO = args.source_root
    if not REPO.is_absolute() or REPO.resolve() != REPO:
        raise ValueError('canonical absolute source checkout required')
    sys.path.insert(0, str(REPO / 'qa/local-ai-functional'))
    from run import derive, write, digest
    from certificates import generate
    sys.path.insert(0, str(REPO / 'deploy/local-ai'))
    from engine import execute, local_engine
    from private_state import init, load, OWNER_LABEL
    from validate_config import rendered
    if not re.fullmatch(r'billionmail-core@sha256:[0-9a-f]{64}', args.image) or not all(re.fullmatch('[0-9a-f]{40}', value) for value in (args.source, args.core_image_source)):
        raise ValueError('exact source and immutable image required')
    if subprocess.check_output(['git', '-C', str(REPO), 'rev-parse', 'HEAD'], text=True).strip() != args.source:
        raise ValueError('QA source checkout mismatch')
    output = args.output.resolve()
    if output.exists():
        raise ValueError('fresh dedicated QA output required')
    output.mkdir(mode=0o700, parents=True)
    state = output / 'private-state'
    init(state, args.image)
    production_values, _ = load(state)
    env = local_engine(production_values, state)
    values = dict(production_values)
    values.update(ADMIN_USERNAME='qaowner', ADMIN_PASSWORD='SyntheticLocalQAOnly-20261130',
                  SafePath='qa-synthetic-mcp-2026', BILLIONMAIL_LOCAL_UI_PORT='4362',
                  BILLIONMAIL_OKWHIP_MCP_ENABLED='true', BILLIONMAIL_OKWHIP_MCP_SEARCH_DAILY_LIMIT='5',
                  BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED='false')
    values = {key: value.replace('172.29.253.', '172.29.251.').replace('fd2a:7c19:36:', 'fd2a:7c19:38:') for key, value in values.items()}
    project = 'okw-mcp-qa-' + values['OWNER_ID'][:12]
    receipt = {'pass': False, 'sdk_source_commit': args.source,
               'core_image_source_commit': args.core_image_source, 'core_image': args.image,
               'product_source_root': str(REPO), 'separate_qa_harness_root': str(HERE),
               'project': project, 'docker_endpoint': env['DOCKER_HOST'],
               'desktop_clients_verified': False, 'real_provider_account_acceptance': False,
               'smtp_delivery_enabled': False, 'host_ports': []}
    base, started, containers = None, False, {}
    token_values = []
    try:
        networks = [ipaddress.ip_network(values['CONSOLE_NET' + str(v)]) for v in (4, 6)]
        ids = execute(['docker', 'network', 'ls', '-q'], env).split()
        existing = json.loads(execute(['docker', 'network', 'inspect', *ids], env)) if ids else []
        for item in existing:
            for entry in item.get('IPAM', {}).get('Config') or []:
                if entry.get('Subnet'):
                    current = ipaddress.ip_network(entry['Subnet'])
                    assert not any(current.version == n.version and current.overlaps(n) for n in networks), 'QA network overlap'
        _, production = rendered(production_values, state, env)
        write(output / 'production-render-private.json', production)
        receipt['production_validator_passed_before_qa_overlay'] = True
        (state / 'runtime.env').write_text(''.join(key + '=' + value + '\n' for key, value in values.items()))
        (state / 'runtime.env').chmod(0o600)
        env = local_engine(values, state)
        certs = output / 'private-certificates'
        generate(certs)
        config = derive(production, project, certs, values)
        config = json.loads(json.dumps(config).replace('172.29.252.', '172.29.251.').replace('fd2a:7c19:37:', 'fd2a:7c19:38:'))
        for service in config['services'].values():
            service.pop('ports', None)
        config['services']['broker']['entrypoint'] = ['/usr/bin/python3', '/qa-local/broker_bootstrap.py']
        for role in ('core', 'broker'):
            config['services'][role]['volumes'].append({'type': 'bind', 'source': str(HERE), 'target': '/qa-local', 'read_only': True})
        write(output / 'compose-private.json', config)
        receipt['qa_only_diff'] = ['own nonce project, owner and resource names', '251 IPv4 and IPv6 :38 internal-only network', 'MCP enabled and local per-client daily limit5 in QA only', 'no host ports or broker egress', 'core-exec local UI Host4362 only', 'synthetic owner account and private600 tokens issued through owner API', 'read-only QA files and temporary TLS CA mounted; production broker imports with test-only pinned TLS fixture', 'no guard policy or production bridge weakening']
        receipt['qa_sha256'] = {'qa/local-mcp-search/' + p.name: digest(p) for p in sorted(HERE.glob('*')) if p.is_file()}
        receipt['production_broker_sha256'] = {str(p.relative_to(REPO)): digest(p) for p in sorted((REPO / 'deploy/local-ai/broker').glob('*.py'))}
        base = ['docker', 'compose', '-p', project, '-f', str(output / 'compose-private.json')]
        execute(base + ['config', '--quiet'], env)
        started = True
        execute(base + ['up', '-d', '--wait', '--wait-timeout', '150', '--pull', 'never'], env, timeout=180)
        for role in config['services']:
            cid = execute(base + ['ps', '-q', role], env).strip()
            info = json.loads(execute(['docker', 'inspect', cid], env))[0]
            assert info['Config']['Labels'].get(OWNER_LABEL) == values['OWNER_ID']
            assert not info['HostConfig'].get('PortBindings')
            containers[role] = cid
            receipt.setdefault('containers', {})[role] = {'image_id': info['Image'], 'networks': sorted(info['NetworkSettings']['Networks']), 'health': info.get('State', {}).get('Health', {}).get('Status')}
        assert all(name.startswith(project + '_') for name in receipt['containers']['broker']['networks'])

        def sql(query):
            return execute(['docker', 'exec', containers['pgsql'], '/bin/sh', '-ec', 'export PGPASSWORD="$POSTGRES_PASSWORD"; exec psql -h /var/run/postgresql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$1"', 'qa', query], env).strip()

        def core(action, data=None):
            result = subprocess.run(['docker', 'exec', '-i', containers['core'], '/usr/bin/python3', '/qa-local/core_setup.py', action], input='' if data is None else json.dumps(data), capture_output=True, text=True, env=env, timeout=60)
            value = json.loads(result.stdout)
            assert result.returncode == 0 and value.get('pass'), 'Owner API QA setup failed without exposing credentials'
            return value

        def counters():
            return json.loads(execute(['docker', 'exec', containers['broker'], '/usr/bin/python3', '-c', "from pathlib import Path; print(Path('/tmp/qa-provider-evidence.json').read_text())"], env))

        before = snapshot(sql)
        assert not any(before.values()), 'Fresh QA business tables must start empty'
        prepared = core('prepare')
        private = output / 'private-sdk'
        private.mkdir(mode=0o700)
        token_ids = []
        for row in prepared['tokens']:
            assert re.fullmatch('bmcp_[A-Za-z0-9_-]{43}', row['token'])
            token_values.append(row['token'])
            target = private / (row['client_id'] + '.token')
            target.write_text(row['token'] + '\n');target.chmod(0o600)
            if row['client_id'] != 'legacy-wa':
                token_ids.append(row['id'])
        profile = private / 'bridge-profile.json'
        receipt['bridge_actual_metadata'] = bridge_profile(execute, env, project, values['OWNER_ID'], containers, profile)
        execute(['docker', 'exec', containers['core'], '/usr/bin/curl', '--version'], env)

        def sdk(phase):
            run = subprocess.run([NODE, str(HERE / 'sdk_driver.mjs'), str(REPO / 'mcp'), phase, str(profile), str(private)], env={'PATH': '/usr/local/bin:/usr/bin:/bin'}, capture_output=True, text=True, timeout=150)
            assert not run.stderr, 'SDK diagnostic refused; raw diagnostics not retained'
            value = json.loads(run.stdout)
            write(output / (phase + '.json'), value)
            assert run.returncode == 0 and value.get('pass'), 'SDK bridge phase failed: ' + phase
        sdk('status')
        receipt['status_provider_counters'] = providers(counters(), False)
        sdk('preview')
        receipt['preview_provider_counters'] = providers(counters(), True)
        core('revoke', token_ids)
        sdk('revoked')
        receipt['revoked_provider_counters'] = providers(counters(), True)
        after = snapshot(sql)
        assert before == after, 'MCP temporary previews changed business tables'
        receipt['business_counts_before'] = before
        receipt['business_counts_after'] = after
        receipt['audit'] = audit(sql, token_values)
        receipt['actual_sdk_stdio_bridge_go_pg_broker_tls_chain'] = True
        receipt['pass'] = True
    except Exception as error:
        receipt['failure_type'] = type(error).__name__
        if containers.get('broker'):
            try:
                receipt['failure_provider_counters'] = counters()
            except Exception:
                receipt['failure_provider_counters_unavailable'] = True
        raise
    finally:
        if started:
            ids = execute(base + ['ps', '-aq'], env).split()
            for cid in ids:
                info = json.loads(execute(['docker', 'inspect', cid], env))[0]
                assert info['Config']['Labels'].get(OWNER_LABEL) == values['OWNER_ID']
                assert info['Config']['Labels'].get('com.docker.compose.project') == project
            execute(base + ['down', '-v', '--remove-orphans', '--timeout', '10'], env, timeout=60)
            for kind in ('container', 'network', 'volume'):
                command = ['docker', 'ps', '-aq'] if kind == 'container' else ['docker', kind, 'ls', '-q']
                assert not execute(command + ['--filter', 'label=' + OWNER_LABEL + '=' + values['OWNER_ID']], env).strip(), 'QA-owned resource remains'
            receipt['cleaned_owned_resources'] = True
        raw = json.dumps(receipt)
        assert not any(secret in raw for secret in ['synthetic-key-', 'bmcp_', *token_values])
        write(output / 'result.json', receipt)
        print(json.dumps(receipt, sort_keys=True))


if __name__ == '__main__':
    main()
