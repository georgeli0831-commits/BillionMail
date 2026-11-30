#!/usr/bin/env python3
"""Local kernel-policy acceptance with pinned Python images, no real app/provider."""
import argparse,hashlib,ipaddress,json,os,subprocess,sys,tempfile,time
from pathlib import Path
HERE=Path(__file__).resolve().parent;REPO=HERE.parents[1];PROFILE=REPO/'deploy/local-ai'
sys.path.insert(0,str(PROFILE))
from engine import local_engine,execute
from private_state import DEFAULTS,FIXED_IMAGES
from docker_fixture import DockerFixture
parser=argparse.ArgumentParser();parser.add_argument('--output',type=Path,required=True);args=parser.parse_args();out=args.output.resolve();out.mkdir(parents=True,exist_ok=False)
env=local_engine({},out);fixture=DockerFixture(env)
BASE=FIXED_IMAGES['BROKER_IMAGE'];GUARD=FIXED_IMAGES['GUARD_IMAGE']
values={k:v for k,v in DEFAULTS.items() if k.startswith(('CONSOLE_','BROKER_IPV','REDIS_IPV'))};networks=[ipaddress.ip_network(values['CONSOLE_NET'+str(v)]) for v in (4,6)]
result={'scope':'new local-ai guard and wrapper only; TCP/HTTP byte fixtures, not actual core/broker/provider','mail_daemon_started':False,'provider_request_sent':False,'host_firewall_changed':False,'host_ports_published':False}
def json_exec(cid,command,input=None):return json.loads(fixture.call(['exec','-i',cid,*command],input=input).stdout)
def probe(mode,cid=None,extra=None):return json_exec(cid or core,['python3','/qa/network_probe.py',mode,*(extra or [])])
def counters():return json_exec(guard,['python3','/opt/billionmail/local-ai/guard/guard.py','counters'])
def stats(cid):return json_exec(cid,['python3','-c',"import json,urllib.request;print(urllib.request.urlopen('http://127.0.0.1:18080',timeout=1).read().decode())"])
def base(network,ipv4=None,ipv6=None,cap=None):
 flags=['--platform','linux/amd64','--pull','never','--network',network,'--read-only','--cap-drop','ALL','--security-opt','no-new-privileges:true','--no-healthcheck','--pids-limit','128','--memory','256m','--tmpfs','/tmp:rw,noexec,nosuid,size=32m']
 if ipv4:flags+=['--ip',ipv4,'--ip6',ipv6]
 if cap:flags+=['--cap-add',cap]
 return flags
try:
 ids=execute(['docker','network','ls','-q'],env).split()
 if ids:
  for net in json.loads(execute(['docker','network','inspect',*ids],env)):
   for item in net.get('IPAM',{}).get('Config') or []:
    if item.get('Subnet'):
     allocated=ipaddress.ip_network(item['Subnet'])
     if any(n.version==allocated.version and n.overlaps(allocated) for n in networks):raise ValueError('fixture subnet already in use; refusing change')
 network=fixture.resource('network',['--driver','bridge','--internal','--ipv6','--subnet',values['CONSOLE_NET4'],'--gateway',values['CONSOLE_GATEWAY4'],'--subnet',values['CONSOLE_NET6'],'--gateway',values['CONSOLE_GATEWAY6']])
 volume=fixture.resource('volume',[])
 common_mount=['--mount','type=bind,source='+str(HERE)+',target=/qa,readonly']
 sink={}
 for role in ('REDIS','BROKER'):
  sink[role]=fixture.create([*base(network,values[role+'_IPV4'],values[role+'_IPV6'],'NET_BIND_SERVICE'),*common_mount,'--entrypoint','/usr/bin/python3',BASE,'-u','/qa/stub_server.py'])
  for retry in range(20):
   try:stats(sink[role]);break
   except RuntimeError:
    if retry==19:raise
    time.sleep(.1)
 flags=base(network,values['CONSOLE_IPV4'],values['CONSOLE_IPV6'],'NET_ADMIN')
 for key,value in values.items():flags+=['--env',key+'='+value]
 guard=fixture.create([*flags,'--mount','type=bind,source='+str(PROFILE/'guard')+',target=/opt/billionmail/local-ai/guard,readonly','--mount','type=volume,source='+volume+',target=/run/local-ai-guard','--entrypoint','/usr/bin/python3',GUARD,'-c','import time;time.sleep(600)'])
 with tempfile.TemporaryDirectory(prefix='private-fixture-',dir=out) as temporary:
  secret=Path(temporary);(secret/'token').write_bytes(os.urandom(32).hex().encode());(secret/'master').write_bytes(os.urandom(32));(secret/'token').chmod(0o600);(secret/'master').chmod(0o600)
  flags=base('container:'+guard,cap='NET_BIND_SERVICE')
  for key,value in values.items():flags+=['--env',key+'='+value]
  for key,value in {'BILLIONMAIL_MAIL_DELIVERY_ENABLED':'false','BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED':'true','BILLIONMAIL_AI_BROKER_URL':'http://'+values['BROKER_IPV4']+':8088','BILLIONMAIL_AI_BROKER_TOKEN_FILE':'/run/secrets/ai-broker-token','BILLIONMAIL_AI_MASTER_KEY_FILE':'/run/secrets/ai-master-key'}.items():flags+=['--env',key+'='+value]
  for path in ('/opt/billionmail/conf','/opt/billionmail/core/data','/opt/billionmail/core/logs','/opt/billionmail/core/template','/etc/ssl/mail'):flags+=['--tmpfs',path+':rw,noexec,nosuid,size=4m']
  flags+=['--mount','type=volume,source='+volume+',target=/run/local-ai-guard,readonly','--mount','type=bind,source='+str(PROFILE/'entrypoint.py')+',target=/opt/billionmail/local-ai/entrypoint.py,readonly','--mount','type=bind,source='+str(secret/'token')+',target=/run/secrets/ai-broker-token,readonly','--mount','type=bind,source='+str(secret/'master')+',target=/run/secrets/ai-master-key,readonly']
  core=fixture.create([*flags,*common_mount,'--entrypoint','/usr/bin/python3',BASE,'-u','/qa/stub_server.py','core'])
  before=probe('matrix');assert len(before['rows'])==32 and all(x['connected'] for x in before['rows']),'positive controls failed'
  time.sleep(.1);sink_before={role:stats(cid) for role,cid in sink.items()}
  fixture.call(['exec',guard,'python3','/opt/billionmail/local-ai/guard/guard.py','install'])
  fixture.call(['exec',guard,'python3','/opt/billionmail/local-ai/guard/guard.py','health'])
  initial=counters();after=probe('matrix');final=counters()
  allowed=lambda r:r['role']=='REDIS' and r['port']==6379 or r['role']=='BROKER' and r['port']==8088
  assert all(row['connected']==allowed(row) for row in after['rows']),'exact-endpoint policy failed'
  assert final['out_tcp4_drop']-initial['out_tcp4_drop']>=14 and final['out_tcp6_drop']-initial['out_tcp6_drop']>=14,'missing active-route DROP counters'
  sink_after={role:stats(cid) for role,cid in sink.items()}
  for role in sink:
   for row in before['rows']:
    if row['role']==role and not allowed(row):
     key=('2' if row['version']=='4' else '10')+':'+str(row['port']);assert sink_after[role].get(key,0)==sink_before[role].get(key,0),'blocked receiver accepted a connection'
  gateway_before=counters();gateway=probe('gateway');udp=probe('udp');gateway_after=counters()
  assert not any(x['connected'] for x in gateway['rows']) and all(udp['denied'])
  assert all(gateway_after[k]>gateway_before[k] for k in ('out_tcp4_drop','out_tcp6_drop','out_udp4_drop','out_udp6_drop'))
  for ip in (values['CONSOLE_IPV4'],'['+values['CONSOLE_IPV6']+']'):assert probe('http',sink['BROKER'],[ip])['status']==200
  wrapper="import os,runpy;os.execv=lambda path,args:print('ATTESTED_WITHOUT_STARTING_CORE');runpy.run_path('/opt/billionmail/local-ai/entrypoint.py',run_name='__main__')"
  attested=fixture.call(['exec','-i',core,'python3','-'],input=wrapper);assert 'ATTESTED_WITHOUT_STARTING_CORE' in attested.stdout
  fixture.call(['stop',sink['BROKER']]);broker_down=probe('matrix');assert all(not row['connected'] for row in broker_down['rows'] if row['role']=='BROKER');assert all(row['connected'] for row in broker_down['rows'] if row['role']=='REDIS' and row['port']==6379)
  fixture.call(['start',sink['BROKER']]);time.sleep(.2);restored=probe('matrix');assert all(row['connected']==allowed(row) for row in restored['rows'])
  corrupt="import json;from pathlib import Path;p=Path('/run/local-ai-guard/ready.json');r=json.loads(p.read_text());r['broker_port']=8089;p.write_text(json.dumps(r))"
  fixture.call(['exec',guard,'python3','-c',corrupt]);negative=fixture.call(['exec','-i',core,'python3','-'],input=wrapper,check=False);assert negative.returncode!=0 and 'ATTESTED_WITHOUT_STARTING_CORE' not in negative.stdout
  fixture.call(['exec',guard,'python3','/opt/billionmail/local-ai/guard/guard.py','install'])
  result.update(status='local_ai_guard_stub_passed',positive=before,negative=after,sink_before=sink_before,sink_after=sink_after,counters_before=initial,counters_after=final,gateway_probe=gateway,gateway_counters_before=gateway_before,gateway_counters_after=gateway_after,udp=udp,http_dual_stack_reply=True,wrapper_preexec_attestation=True,wrong_broker_marker_refused=True,broker_down_no_new_external_route=True,broker_restore_exact_policy=True)
except Exception as error:result.update(status='failed',error=str(error));raise
finally:
 result['cleanup']=fixture.cleanup();result['source_sha256']={str(p.relative_to(REPO)):hashlib.sha256(p.read_bytes()).hexdigest() for p in [PROFILE/'entrypoint.py',*sorted((PROFILE/'guard').glob('*.py'))]}
 (out/'validation-result.json').write_text(json.dumps(result,indent=2)+'\n');print(json.dumps({'status':result['status'],'cleanup':result['cleanup']},sort_keys=True),flush=True)
