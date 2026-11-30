"""Validate the one local AI composition, not arbitrary overlays or proxy setups."""
import json,stat
from pathlib import Path
from private_state import PROJECT,PROFILE,OWNER_LABEL,PROFILE_LABEL
from engine import execute
HERE=Path(__file__).resolve().parent
CORE_ENTRY=['/usr/bin/python3','/opt/billionmail/local-ai/entrypoint.py']
GUARD_ENTRY=['/usr/bin/python3','/opt/billionmail/local-ai/guard/guard.py']
BROKER_ENTRY=['/usr/bin/python3','/opt/billionmail/local-ai/broker/server.py']
HTTP_HEALTH=['CMD','/usr/bin/python3','-c',"import urllib.request; urllib.request.urlopen('http://127.0.0.1:80/favicon.ico', timeout=2).close()"]
BROKER_HEALTH=['CMD','/usr/bin/python3','-c',"import urllib.request; urllib.request.urlopen('http://127.0.0.1:8088/health', timeout=2).close()"]
PG_COMMAND=['postgres','-c','listen_addresses=','-c','unix_socket_directories=/var/run/postgresql']
REDIS_COMMAND=['umask 077; printf "requirepass %s\\n" "$${REDISPASS}" >/tmp/redis.conf; exec redis-server /tmp/redis.conf --save "" --appendonly no']
VOLUMES={'guard-state','pg-data','pg-socket','core-conf','core-data','core-logs','core-templates','core-ssl'}

def fail(message):raise ValueError(message)
def bind(source,target):return ('bind',str(source),target,True)
def volume(source,target,ro=False):return ('volume',source,target,ro)
def mounts(service):return {(m['type'],m['source'],m['target'],bool(m.get('read_only'))) for m in service.get('volumes',[])}

def rendered(values,state,env):
 base=['docker','compose','-p',PROJECT,'-f',str(HERE/'compose.yaml'),'--env-file',str(state/'runtime.env')]
 config=json.loads(execute(base+['config','--format','json'],env))
 validate(config,values,state,env)
 return base,config

def validate(config,values,state,env):
 if set(config.get('services',{}))!={'core','guard','pgsql','redis','broker'} or set(config.get('networks',{}))!={'isolated','egress'} or set(config.get('volumes',{}))!=VOLUMES:fail('fixed local services/networks/volumes required')
 if config.get('configs') or config.get('secrets'):fail('unexpected configuration sources')
 expected_labels={OWNER_LABEL:values['OWNER_ID'],PROFILE_LABEL:PROFILE}
 if values['CONSOLE_IPV4']!='172.29.253.12':fail('fixed UI reverse-proxy core address required')
 for kind in ('networks','volumes'):
  for role,item in config[kind].items():
   if item.get('name')!=PROJECT+'_'+role or item.get('external') or item.get('driver_opts') or item.get('labels')!=expected_labels:fail('owned fixed resource definitions required')
   if item.get('driver','bridge' if kind=='networks' else 'local')!=('bridge' if kind=='networks' else 'local'):fail('custom resource driver refused')
 isolated=config['networks']['isolated'];egress=config['networks']['egress']
 if not isolated.get('internal') or not isolated.get('enable_ipv6') or egress.get('internal') or egress.get('ipam'):fail('internal dual-stack network plus broker-only egress required')
 expected_ipam=[{'subnet':values['CONSOLE_NET'+str(v)],'gateway':values['CONSOLE_GATEWAY'+str(v)]} for v in (4,6)]
 if isolated.get('ipam',{}).get('config')!=expected_ipam:fail('static internal network changed')
 expected_mounts={
  'guard':{bind(HERE/'guard','/opt/billionmail/local-ai/guard'),volume('guard-state','/run/local-ai-guard')},
  'core':{bind(HERE/'entrypoint.py','/opt/billionmail/local-ai/entrypoint.py'),bind(state/'runtime.env','/opt/billionmail/.env'),bind(state/'ai-broker-token','/run/secrets/ai-broker-token'),bind(state/'ai-master-key','/run/secrets/ai-master-key'),volume('guard-state','/run/local-ai-guard',True),volume('pg-socket','/opt/billionmail/postgresql-socket',True),volume('core-conf','/opt/billionmail/conf'),volume('core-data','/opt/billionmail/core/data'),volume('core-logs','/opt/billionmail/core/logs'),volume('core-templates','/opt/billionmail/core/template'),volume('core-ssl','/etc/ssl/mail')},
  'broker':{bind(HERE/'broker','/opt/billionmail/local-ai/broker'),bind(HERE/'providers.json','/opt/billionmail/local-ai/providers.json'),bind(state/'ai-broker-token','/run/secrets/ai-broker-token')},
  'pgsql':{volume('pg-data','/var/lib/postgresql/data'),volume('pg-socket','/var/run/postgresql')},'redis':set(),
 }
 entrypoints={'core':CORE_ENTRY,'guard':GUARD_ENTRY,'broker':BROKER_ENTRY,'redis':['/bin/sh','-ec']}
 for name,service in config['services'].items():
  if service.get('labels')!=expected_labels or service.get('platform')!='linux/amd64' or service.get('image')!=values[{'pgsql':'PG_IMAGE'}.get(name,name.upper()+'_IMAGE')] or service.get('pull_policy')!='never' or service.get('build'):fail('verified local immutable images and owner labels required')
  forbidden=('privileged','pid','ipc','uts','userns_mode','devices','device_cgroup_rules','sysctls','links','external_links','volumes_from','configs','secrets','container_name','extra_privileged','post_start','pre_stop')
  if any(service.get(k) for k in forbidden):fail('additional privileges/namespaces/hooks refused')
  if service.get('security_opt')!=['no-new-privileges:true']:fail('fixed no-new-privileges required')
  if name in entrypoints and service.get('entrypoint')!=entrypoints[name]:fail('fixed local entrypoint required')
  commands={'core':[],'guard':['run'],'broker':[],'pgsql':PG_COMMAND}
  if name in commands and service.get('command')!=commands[name]:fail('custom service command refused')
  if name=='redis':
   command=service.get('command')
   if not isinstance(command,list) or len(command)!=1 or command[0].replace('$$','$')!=REDIS_COMMAND[0].replace('$$','$'):fail('fixed Redis command required')
  if name!='pgsql' and (not service.get('read_only') or set(service.get('cap_drop',[]))!={'ALL'}):fail('read-only unprivileged service required')
  if set(service.get('cap_add',[]))!={'guard':{'NET_ADMIN'},'core':{'NET_BIND_SERVICE'}}.get(name,set()):fail('unexpected capabilities refused')
  if name=='pgsql' and set(service.get('cap_drop',[]))!={'NET_ADMIN','NET_RAW'}:fail('PostgreSQL namespace capabilities refused')
  if service.get('ports') and name!='broker':fail('only fixed loopback UI may be published')
  if service.get('extra_hosts') and name!='guard':fail('custom host mapping refused')
  expected_tmpfs={'core':['/tmp:rw,noexec,nosuid,size=64m'],'broker':['/tmp:rw,noexec,nosuid,size=32m'],'redis':['/tmp:rw,noexec,nosuid,size=16m','/data:rw,noexec,nosuid,size=16m']}.get(name,[])
  if service.get('tmpfs',[])!=expected_tmpfs:fail('unexpected temporary mount')
  if service.get('dns') or service.get('dns_search') or service.get('dns_opt'):fail('custom DNS refused')
  if mounts(service)!=expected_mounts[name] or len(service.get('volumes',[]))!=len(expected_mounts[name]):fail('unexpected private storage/bind mount')
  for mount in service.get('volumes',[]):
   if mount['type']=='bind':
    path=Path(mount['source']);mode=path.lstat()
    if path.is_symlink() or not (stat.S_ISREG(mode.st_mode) or stat.S_ISDIR(mode.st_mode)):fail('bind source must be real regular file/directory')
  network_mode=service.get('network_mode');networks=service.get('networks',{})
  if name=='core':
   if network_mode!='service:guard' or networks:fail('core must share only new guard namespace')
  elif name=='pgsql':
   if network_mode!='none' or networks:fail('PostgreSQL may use only Unix socket')
  elif network_mode or set(networks)!=({'isolated','egress'} if name=='broker' else {'isolated'}):fail('unexpected external network')
  if name in ('guard','redis','broker'):
   prefix={'guard':'CONSOLE','redis':'REDIS','broker':'BROKER'}[name]
   if networks['isolated'].get('ipv4_address')!=values[prefix+'_IPV4'] or networks['isolated'].get('ipv6_address')!=values[prefix+'_IPV6']:fail('fixed internal service IP required')
  health=service.get('healthcheck',{})
  if health.get('disable'):fail('healthcheck required')
  if name in ('guard','core','broker') and health.get('test')!={'guard':['CMD',*GUARD_ENTRY,'health'],'core':HTTP_HEALTH,'broker':BROKER_HEALTH}[name]:fail('fixed local healthcheck required')
  metadata=json.loads(execute(['docker','image','inspect','--platform','linux/amd64',service['image']],env))[0]
  if metadata['Os']!='linux' or metadata['Architecture']!='amd64':fail('linux/amd64 image required')
  if name=='core' and metadata.get('Config',{}).get('Labels',{}).get('org.okwhip.local-ai.profile')!=PROFILE:fail('verified new local-functional core image required')
  if name=='guard' and metadata.get('Config',{}).get('Labels',{}).get('org.okwhip.console-guard.policy')!='console-v1':fail('verified guard runtime base required')
 guard=config['services']['guard'];core=config['services']['core'];broker=config['services']['broker']
 ports=broker.get('ports',[])
 if len(ports)!=1 or any(ports[0].get(k)!=v for k,v in {'host_ip':'127.0.0.1','published':'4361','target':80,'protocol':'tcp'}.items()):fail('UI publication must be exactly127.0.0.1:4361:80/tcp')
 if guard.get('extra_hosts')!=['redis='+values['REDIS_IPV4']]:fail('only fixed Redis hosts entry allowed')
 for key,wanted in {'BILLIONMAIL_MAIL_DELIVERY_ENABLED':'false','BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED':'true','BILLIONMAIL_AI_BROKER_URL':'http://'+values['BROKER_IPV4']+':8088','BILLIONMAIL_AI_BROKER_TOKEN_FILE':'/run/secrets/ai-broker-token','BILLIONMAIL_AI_MASTER_KEY_FILE':'/run/secrets/ai-master-key','FAIL2BAN_INIT':'n','HTTP_PORT':'80','HTTPS_PORT':'443'}.items():
  if core.get('environment',{}).get(key)!=wanted:fail('local safety environment changed')
 wanted_broker={'PYTHONDONTWRITEBYTECODE':'1','BILLIONMAIL_LOCAL_UI_PORT':'4361','BILLIONMAIL_AI_BROKER_TOKEN_FILE':'/run/secrets/ai-broker-token','BILLIONMAIL_AI_BROKER_CORE_IPS':values['CONSOLE_IPV4']+','+values['CONSOLE_IPV6'],'BILLIONMAIL_AI_PROVIDER_CATALOG':'/opt/billionmail/local-ai/providers.json'}
 if broker.get('environment')!=wanted_broker:fail('broker must receive only fixed private token/catalog and core addresses')
 if set(core.get('depends_on',{}))!={'guard','pgsql','redis','broker'} or any(x.get('condition')!='service_healthy' for x in core['depends_on'].values()):fail('core must wait for all dependencies healthy')

 if core.get('environment')!=values:fail('core may receive only the validated private runtime environment')
 wanted_guard={p+'_IPV'+v:values[p+'_IPV'+v] for p in ('CONSOLE','REDIS','BROKER') for v in ('4','6')}
 if guard.get('environment')!=wanted_guard:fail('guard address configuration changed')
 if config['services']['pgsql'].get('environment')!={'POSTGRES_DB':'billionmail','POSTGRES_USER':'billionmail','POSTGRES_PASSWORD':values['DBPASS'],'POSTGRES_INITDB_ARGS':'--auth-local=scram-sha-256 --auth-host=reject'}:fail('PostgreSQL configuration changed')
 if config['services']['redis'].get('environment')!={'REDISPASS':values['REDISPASS']}:fail('Redis configuration changed')
