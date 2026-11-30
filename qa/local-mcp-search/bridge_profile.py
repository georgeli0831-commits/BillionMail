"""Read actual own-container metadata for the unchanged production SDK bridge."""
import json
from pathlib import Path

FORMAT = '{"id":{{json .Id}},"name":{{json .Name}},"image":{{json .Image}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},"owner":{{json (index .Config.Labels "org.okwhip.local-ai.owner")}},"mode":{{json .HostConfig.NetworkMode}},"caps":{{json .HostConfig.CapAdd}}}'


def create(execute, env, project, owner, containers, output):
    data = {}
    for role in ('core', 'guard'):
        value = json.loads(execute(['docker', 'inspect', '--type', 'container', '--format', FORMAT, containers[role]], env))
        assert value['project'] == project and value['owner'] == owner
        assert value['id'] == containers[role]
        value['netns'] = execute(['docker', 'exec', value['id'], '/bin/busybox', 'readlink', '/proc/self/ns/net'], env).strip()
        data[role] = value
    actual = output.parent / 'metadata-readback.json'
    actual.write_text(json.dumps(data, sort_keys=True) + '\n')
    actual.chmod(0o600)
    assert data['core']['mode'] == 'container:' + containers['guard']
    assert data['core']['netns'] == data['guard']['netns']
    assert data['core']['caps'] in (['NET_BIND_SERVICE'], ['CAP_NET_BIND_SERVICE']), 'Only the exact single production capability is permitted'
    profile = {'version': 1, 'docker_host': env['DOCKER_HOST'], 'project': project,
               'net_namespace': data['core']['netns']}
    for role in data:
        profile.update({role + '_id': data[role]['id'], role + '_name': data[role]['name'].removeprefix('/'), role + '_image': data[role]['image']})
    output.write_text(json.dumps(profile, sort_keys=True) + '\n')
    output.chmod(0o600)
    return {'actual_metadata': True, 'same_netns': True,
            'core_cap_add': data['core']['caps'], 'core_network_mode': data['core']['mode']}
