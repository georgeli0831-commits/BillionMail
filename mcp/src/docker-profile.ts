import path from 'node:path';
import { readPrivateFile } from './private-file.js';

export interface DockerProfile {
  version: 1;
  docker_host: string;
  project: string;
  core_id: string;
  core_name: string;
  core_image: string;
  guard_id: string;
  guard_name: string;
  guard_image: string;
  net_namespace: string;
}
const keys = ['version', 'docker_host', 'project', 'core_id', 'core_name', 'core_image', 'guard_id', 'guard_name', 'guard_image', 'net_namespace'];
const record = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value);

export function dockerProfile(value: unknown): DockerProfile {
  if (!record(value) || Object.keys(value).length !== keys.length || !keys.every(key => Object.hasOwn(value, key))) throw new Error('Local bridge profile refused.');
  const text = (key: string, pattern: RegExp) => typeof value[key] === 'string' && pattern.test(value[key] as string);
  const endpoint = value.docker_host;
  if (value.version !== 1 || typeof endpoint !== 'string' || !endpoint.startsWith('unix:///') || /[\s\x00?#]/.test(endpoint) || path.resolve(endpoint.slice(7)) !== endpoint.slice(7) ||
    !text('project', /^[a-z0-9][a-z0-9_.-]{0,62}$/) || !text('core_name', /^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/) || !text('guard_name', /^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/) ||
    !text('core_id', /^[a-f0-9]{64}$/) || !text('guard_id', /^[a-f0-9]{64}$/) || value.core_id === value.guard_id ||
    !text('core_image', /^sha256:[a-f0-9]{64}$/) || !text('guard_image', /^sha256:[a-f0-9]{64}$/) || !text('net_namespace', /^net:\[[1-9][0-9]{1,19}\]$/)) throw new Error('Local bridge profile refused.');
  return value as unknown as DockerProfile;
}

export function readDockerProfile(file: string): DockerProfile {
  try { return dockerProfile(JSON.parse(readPrivateFile(file, 8192).toString('utf8'))); }
  catch { throw new Error('Local bridge profile refused.'); }
}

// Read selected metadata only. Never collect Config.Env or private mount contents.
export const INSPECT_FORMAT = '{"id":{{json .Id}},"name":{{json .Name}},"image":{{json .Image}},"running":{{json .State.Running}},"paused":{{json .State.Paused}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},"network_mode":{{json .HostConfig.NetworkMode}},"privileged":{{json .HostConfig.Privileged}},"cap_add":{{json .HostConfig.CapAdd}},"cap_drop":{{json .HostConfig.CapDrop}},"ports":{{json .HostConfig.PortBindings}},"mount_sources":[{{range $i,$m := .Mounts}}{{if $i}},{{end}}{{json $m.Source}}{{end}}],"mount_destinations":[{{range $i,$m := .Mounts}}{{if $i}},{{end}}{{json $m.Destination}}{{end}}]}';

export function validateContainer(value: unknown, profile: DockerProfile, service: 'core' | 'guard'): void {
  if (!record(value) || value.id !== profile[`${service}_id`] || value.name !== '/' + profile[`${service}_name`] || value.image !== profile[`${service}_image`] ||
    value.project !== profile.project || value.service !== service || value.running !== true || value.paused !== false || value.privileged !== false || value.network_mode === 'host' ||
    (value.ports !== null && (!record(value.ports) || Object.keys(value.ports).length !== 0))) throw new Error('Local bridge target refused.');
  if (service === 'core') {
    if (value.network_mode !== 'container:' + profile.guard_id || !Array.isArray(value.cap_add) || value.cap_add.length !== 1 || (value.cap_add[0] !== 'NET_BIND_SERVICE' && value.cap_add[0] !== 'CAP_NET_BIND_SERVICE') ||
      !Array.isArray(value.cap_drop) || value.cap_drop.length !== 1 || value.cap_drop[0] !== 'ALL' || !Array.isArray(value.mount_sources) || value.mount_sources.some(v => typeof v !== 'string' || profile.docker_host.slice(7) === v || profile.docker_host.slice(7).startsWith(v.replace(/\/$/, '') + '/') || /docker\.sock|podman\.sock|containerd\.sock/.test(v)) ||
      !Array.isArray(value.mount_destinations) || value.mount_destinations.some(v => typeof v !== 'string' || /docker\.sock|podman\.sock|containerd\.sock/.test(v))) throw new Error('Local bridge target refused.');
  }
}
