"""Reuse only this private state's resources. Never remove a volume/network."""
import ipaddress,json,socket
from private_state import PROJECT,OWNER_LABEL,PROFILE_LABEL,PROFILE
from engine import execute

def owned(item,owner,kind,role=None):
 labels=(item.get('Config',{}).get('Labels') if kind=='container' else item.get('Labels')) or {}
 if labels.get(OWNER_LABEL)!=owner or labels.get(PROFILE_LABEL)!=PROFILE or labels.get('com.docker.compose.project')!=PROJECT:raise ValueError('foreign or unlabelled local resource name refused')
 if role and labels.get('com.docker.compose.'+('service' if kind=='container' else kind))!=role:raise ValueError('local resource role mismatch')

def preflight(config,values,networks,env,for_start=False):
 owner=values['OWNER_ID'];ui_exists=False
 for kind,items in [('volume',config['volumes']),('network',config['networks'])]:
  names=execute(['docker',kind,'ls','--format','{{.Name}}'],env).splitlines()
  for role,settings in items.items():
   name=settings['name']
   if name in names:
    data=json.loads(execute(['docker',kind,'inspect',name],env))[0];owned(data,owner,kind,role)
    if data.get('Driver')!=('bridge' if kind=='network' else 'local') or data.get('Options'):raise ValueError('existing custom resource driver/options refused')
    if kind=='network':
     if bool(data.get('Internal'))!=(role=='isolated') or role=='isolated' and not data.get('EnableIPv6'):raise ValueError('existing network isolation changed')
     if role=='isolated':
      actual=[{k.lower():v for k,v in item.items()} for item in data.get('IPAM',{}).get('Config',[])]
      if actual!=config['networks']['isolated']['ipam']['config']:raise ValueError('existing internal subnet/gateway changed')
 for role in config['services']:
  name=PROJECT+'-'+role+'-1'
  ids=execute(['docker','ps','-aq','--no-trunc','--filter','name=^/'+name+'$'],env).split()
  if ids:
   if len(ids)!=1:raise ValueError('ambiguous service name refused')
   data=json.loads(execute(['docker','inspect',ids[0]],env))[0];owned(data,owner,'container',role)
   if role=='broker':
    ui_exists=data['State']['Running']
    ports=data['HostConfig'].get('PortBindings') or {}
    if data['State']['Running'] and ports!={'80/tcp':[{'HostIp':'127.0.0.1','HostPort':'4361'}]}:raise ValueError('existing local UI publication changed')
 ids=execute(['docker','network','ls','-q'],env).split()
 if ids:
  for network in json.loads(execute(['docker','network','inspect',*ids],env)):
   labels=network.get('Labels') or {}
   same=labels.get(OWNER_LABEL)==owner and labels.get(PROFILE_LABEL)==PROFILE and labels.get('com.docker.compose.project')==PROJECT
   for ipam in network.get('IPAM',{}).get('Config') or []:
    if not ipam.get('Subnet'):continue
    subnet=ipaddress.ip_network(ipam['Subnet'])
    if any(subnet.version==net.version and subnet.overlaps(net) for net in networks) and not same:raise ValueError('requested subnet overlaps another local network')
 if for_start and not ui_exists:
  with socket.socket() as check:
   try:check.bind(('127.0.0.1',4361))
   except OSError:raise ValueError('local UI port4361 already occupied')
