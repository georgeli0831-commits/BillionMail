#!/usr/bin/env python3
"""Dedicated actual Go/PG/broker QA; not the user's launch profile or provider test."""
import argparse
import copy
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
sys.path.insert(0, str(REPO / 'deploy/local-ai'))
from engine import execute, local_engine
from private_state import init, load, OWNER_LABEL, PROFILE_LABEL
from validate_config import rendered
from certificates import generate


def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + '\n')
    path.chmod(0o600)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def derive(production, project, certs, qa_values):
    # Production validation happens before any QA-only address/environment
    # changes. Never weaken the product's fixed UI reverse-proxy target check.
    config = json.loads(json.dumps(copy.deepcopy(production)).replace('172.29.253.', '172.29.252.').replace('fd2a:7c19:36:', 'fd2a:7c19:37:'))
    config['name'] = project
    config['services']['core']['environment'] = dict(qa_values)
    for kind in ('networks', 'volumes'):
        for role, item in config[kind].items():
            item['name'] = project + '_' + role
    config['networks'].pop('egress')
    config['services']['broker']['networks'].pop('egress')
    for service in config['services'].values():
        service.pop('ports', None)
    config['services']['broker']['ports'] = [{'mode': 'ingress', 'target': 80, 'published': '4362', 'protocol': 'tcp', 'host_ip': '127.0.0.1'}]
    config['services']['broker']['entrypoint'] = ['/usr/bin/python3', '/qa/broker_fixture.py']
    for role in ('core', 'broker'):
        config['services'][role]['volumes'].append({'type': 'bind', 'source': str(HERE), 'target': '/qa', 'read_only': True})
    config['services']['broker']['volumes'].append({'type': 'bind', 'source': str(certs), 'target': '/qa-certs', 'read_only': True})
    # Tests must explicitly use the owner's second loopback port, never production 4361.
    for role in ('core', 'broker'):
        env = config['services'][role].get('environment', {})
        if 'BILLIONMAIL_LOCAL_UI_PORT' in env:
            env['BILLIONMAIL_LOCAL_UI_PORT'] = '4362'
    return config


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--image', required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--browser-window', type=int, default=0)
    args = parser.parse_args()
    if not re.fullmatch(r'billionmail-core@sha256:[0-9a-f]{64}', args.image):
        raise ValueError('immutable new core required')
    if not 0 <= args.browser_window <= 1800:
        raise ValueError('browser observation window must be 0..1800 seconds')
    output = args.output.resolve()
    if output.exists():
        raise ValueError('fresh dedicated artifact directory required')
    output.mkdir(mode=0o700, parents=True)
    state = output / 'private-state'
    init(state, args.image)
    production_values, _ = load(state)
    env = local_engine(production_values, state)
    values = dict(production_values)
    values['ADMIN_USERNAME'] = 'qaowner'
    values['ADMIN_PASSWORD'] = 'SyntheticLocalQAOnly-20261130'
    values['SafePath'] = 'qa-synthetic-functional-2026'
    values['BILLIONMAIL_LOCAL_UI_PORT'] = '4362'
    values['BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED'] = 'false'
    # Pick a distinct declared /24 and /64, and reject overlap with existing networks.
    for key, value in list(values.items()):
        if '172.29.253.' in value:
            values[key] = value.replace('172.29.253.', '172.29.252.')
        if 'fd2a:7c19:36:' in value:
            values[key] = value.replace('fd2a:7c19:36:', 'fd2a:7c19:37:')
    networks = [ipaddress.ip_network(values['CONSOLE_NET' + str(version)]) for version in (4, 6)]
    project = 'okw-ai-qa-' + values['OWNER_ID'][:12]
    receipt = {'pass': False, 'source_commit': execute(['git', '-C', str(REPO), 'rev-parse', 'HEAD'], env).strip(), 'project': project, 'core_image': args.image, 'docker_endpoint': env['DOCKER_HOST'], 'local_only': True, 'synthetic_provider_protocols': True, 'real_provider_account_acceptance': False, 'host_port': '127.0.0.1:4362', 'smtp_delivery_enabled': False}
    base = None
    started = False
    try:
        ids = execute(['docker', 'network', 'ls', '-q'], env).split()
        existing = json.loads(execute(['docker', 'network', 'inspect', *ids], env)) if ids else []
        for network in existing:
            for entry in (network.get('IPAM', {}).get('Config') or []):
                if entry.get('Subnet'):
                    current = ipaddress.ip_network(entry['Subnet'])
                    if any(current.version == candidate.version and current.overlaps(candidate) for candidate in networks):
                        raise ValueError('QA subnet overlaps existing network')
        _, production = rendered(production_values, state, env)
        write(output / 'production-render-private.json', production)
        receipt['production_validator_passed_before_qa_overlay'] = True
        (state / 'runtime.env').write_text(''.join(key + '=' + value + '\n' for key, value in values.items()))
        (state / 'runtime.env').chmod(0o600)
        env = local_engine(values, state)
        certs = output / 'private-certificates'
        generate(certs)
        config = derive(production, project, certs, values)
        write(output / 'compose-private.json', config)
        receipt['test_differences'] = ['own nonce project/resource names and owner', 'distinct private IPv4/IPv6 subnet', 'broker host port 4362 instead of production 4361 (API checks use core exec)', 'no broker egress network', 'QA-only broker bootstrap importing production server/policy/upstream; pinned verified HTTPS fixture and QA subnet UI target', 'read-only QA files/core and TLS certificates/broker mounts', 'local UI port 4362 where declared', 'Brave storage rights false initially, then synthetic-only entitlement true for discover phase; no real plan attestation']
        receipt['source_sha256'] = {str(path.relative_to(REPO)): digest(path) for path in sorted((REPO / 'deploy/local-ai/broker').glob('*.py'))}
        receipt['compose_sha256'] = digest(output / 'compose-private.json')
        receipt['production_render_sha256'] = digest(output / 'production-render-private.json')
        base = ['docker', 'compose', '-p', project, '-f', str(output / 'compose-private.json')]
        execute(base + ['config', '--quiet'], env)
        started = True
        execute(base + ['up', '-d', '--wait', '--wait-timeout', '150', '--pull', 'never'], env, timeout=180)
        containers = {}
        for role in config['services']:
            cid = execute(base + ['ps', '-q', role], env).strip()
            info = json.loads(execute(['docker', 'inspect', cid], env))[0]
            assert info['Config']['Labels'].get(OWNER_LABEL) == values['OWNER_ID']
            containers[role] = cid
            receipt.setdefault('containers', {})[role] = {'image_id': info['Image'], 'networks': sorted(info['NetworkSettings']['Networks']), 'health': info.get('State', {}).get('Health', {}).get('Status')}
        assert all(name.startswith(project + '_') for name in receipt['containers']['broker']['networks'])
        def core(stage, state_data=None):
            result = subprocess.run(['docker', 'exec', '-i', containers['core'], '/usr/bin/python3', '/qa/core_driver.py', stage], input='' if state_data is None else json.dumps(state_data), capture_output=True, text=True, env=env, timeout=240)
            (output / (stage + '.stderr.txt')).write_text(result.stderr)
            parsed = json.loads(result.stdout.strip())
            write(output / (stage + '.json'), parsed)
            assert result.returncode == 0 and parsed.get('pass'), 'QA ' + stage + ' stage failed; inspect bounded receipt'
            return parsed
        first = core('initial')
        def sql(query):
            return execute(['docker', 'exec', containers['pgsql'], '/bin/sh', '-ec', 'export PGPASSWORD="$POSTGRES_PASSWORD"; exec psql -h /var/run/postgresql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$1"', 'qa', query], env).strip()
        assert sql('SELECT count(*) FROM okwhip_sourcing_discovery_runs') == '0', 'Ephemeral or denied discovery persisted a run'
        receipt['rights_false_no_discovery_rows'] = True
        assert sql('SELECT count(*) FROM okwhip_sourcing_companies') == '3', 'Preview created an unexpected company'
        assert sql('SELECT count(*) FROM bm_contacts') == '0', 'Preview created a contact'
        receipt['preview_no_additional_company_or_contact_rows'] = True
        # Explicit QA operator phase change; no browser/API may grant rights.
        values['BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED'] = 'true'
        (state / 'runtime.env').write_text(''.join(key + '=' + value + '\n' for key, value in values.items()))
        config['services']['core']['environment']['BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED'] = 'true'
        write(output / 'compose-private.json', config)
        receipt['entitled_compose_sha256'] = digest(output / 'compose-private.json')
        execute(base + ['up', '-d', '--wait', '--wait-timeout', '90', '--no-deps', '--force-recreate', 'core'], env, timeout=120)
        containers['core'] = execute(base + ['ps', '-q', 'core'], env).strip()
        entitlement = core('entitled', first)
        first['sourcing'].update(entitlement['sourcing'])
        execute(base + ['restart', 'core'], env, timeout=45)
        for _ in range(90):
            inspect = json.loads(execute(['docker', 'inspect', containers['core']], env))[0]
            if inspect.get('State', {}).get('Health', {}).get('Status') == 'healthy':
                break
            time.sleep(1)
        core('restart', first)
        counters = json.loads(execute(['docker', 'exec', containers['broker'], '/usr/bin/python3', '-c', "from pathlib import Path; print(Path('/tmp/qa-provider-evidence.json').read_text())"], env))
        write(output / 'provider-protocol-counts.json', counters)
        for host in ('api.openai.com', 'api.deepseek.com', 'dashscope.aliyuncs.com', 'api.anthropic.com'):
            assert counters.get(host + ':models') == 1
            assert counters.get(host + (':native_generate' if host == 'api.anthropic.com' else ':generate')) == 2
            assert counters.get(host + ':intentional_error') == 1 and not counters.get(host + ':auth_rejected')
        assert counters.get('api.anthropic.com:native_stream') == 1 and counters.get('api.search.brave.com:search') == 2
        for host in ('google.serper.dev', 'api.tavily.com', 'api.exa.ai', 'api.hunter.io'):
            assert counters.get(host + ':search') == 2 and not counters.get(host + ':auth_rejected')
        receipt['additional_search_provider_requests_by_host'] = {host: counters[host + ':search'] for host in ('google.serper.dev', 'api.tavily.com', 'api.exa.ai', 'api.hunter.io')}
        receipt['pass'] = True
        if args.browser_window:
            write(output / 'browser-ready-private.json', {'url': 'http://127.0.0.1:4362/' + values['SafePath'], 'username': values['ADMIN_USERNAME'], 'password': values['ADMIN_PASSWORD'], 'synthetic_qa_account_only': True, 'completion_file': str(output / 'browser-complete')})
            print(json.dumps({'browser_ready': True, 'private_receipt': str(output / 'browser-ready-private.json')}), flush=True)
            deadline = time.monotonic() + args.browser_window
            while time.monotonic() < deadline and not (output / 'browser-complete').exists():
                time.sleep(1)
            receipt['browser_observation_completion_file'] = (output / 'browser-complete').exists()
    except Exception as error:
        receipt['failure'] = type(error).__name__ + ': ' + str(error)[:250]
        if base and started:
            broker_id = execute(base + ['ps', '-q', 'broker'], env).strip()
            if broker_id:
                counters = execute(['docker', 'exec', broker_id, '/usr/bin/python3', '-c', "from pathlib import Path; print(Path('/tmp/qa-provider-evidence.json').read_text())"], env)
                write(output / 'failure-provider-counters.json', json.loads(counters))
        raise
    finally:
        if started:
            # Only the dedicated, verified owner/project resources may be deleted.
            ids = execute(base + ['ps', '-aq'], env).split()
            for cid in ids:
                info = json.loads(execute(['docker', 'inspect', cid], env))[0]
                assert info['Config']['Labels'].get(OWNER_LABEL) == values['OWNER_ID']
                assert info['Config']['Labels'].get('com.docker.compose.project') == project
            execute(base + ['down', '-v', '--remove-orphans', '--timeout', '10'], env, timeout=60)
            receipt['cleaned_owned_resources'] = not execute(['docker', 'ps', '-aq', '--filter', 'label=' + OWNER_LABEL + '=' + values['OWNER_ID']], env).strip()
            for resource in ('network', 'volume'):
                assert not execute(['docker', resource, 'ls', '-q', '--filter', 'label=' + OWNER_LABEL + '=' + values['OWNER_ID']], env).strip(), 'Dedicated QA resources remain'
        write(output / 'result.json', receipt)
        print(json.dumps(receipt, sort_keys=True))


if __name__ == '__main__':
    main()
