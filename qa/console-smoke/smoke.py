#!/usr/bin/env python3
"""Real local console smoke: immutable images, fresh owned fixtures, no mail/provider."""
import argparse,hashlib,importlib.util,json,os,re,secrets,subprocess,time
from pathlib import Path
from fixtures import OwnedFixtures,refuse_existing_names
HERE=Path(__file__).resolve().parent
REPO=HERE.parents[1]
PROFILE=REPO/'deploy/console'
parser=argparse.ArgumentParser(description=__doc__)
for image in ('core','guard','pg','redis'):parser.add_argument('--'+image+'-image',required=True)
parser.add_argument('--output',type=Path,required=True,help='new private absolute artifact directory')
args=parser.parse_args()
images={key.upper()+'_IMAGE':getattr(args,key+'_image') for key in ('core','guard','pg','redis')}
if any(not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._/:\-]*@sha256:[0-9a-f]{64}',ref) for ref in images.values()):parser.error('immutable repository@sha256 refs required')
if not args.output.is_absolute():parser.error('absolute new output directory required')
OUT=args.output.resolve();OUT.mkdir(parents=True,mode=0o700,exist_ok=False)
ENV_PATH=OUT/'runtime.private.env'
spec=importlib.util.spec_from_file_location('console_launcher',PROFILE/'launch.py')
launcher=importlib.util.module_from_spec(spec);spec.loader.exec_module(launcher)

def make_env(images):
 values=dict(line.split('=',1) for line in (PROFILE/'runtime.env.example').read_text().splitlines() if line and not line.startswith('#'))
 values.update(**images,DBPASS=secrets.token_hex(24),REDISPASS=secrets.token_hex(24),ADMIN_PASSWORD=secrets.token_hex(24),SafePath=secrets.token_hex(12),ADMIN_USERNAME='synthetic_owner')
 descriptor=os.open(ENV_PATH,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
 with os.fdopen(descriptor,'w') as stream:stream.write(''.join(k+'='+v+'\n' for k,v in values.items()))
 return values

def load():
 values,nets=launcher.private_env(ENV_PATH);base,env,config=launcher.rendered(values,ENV_PATH);launcher.check_conflicts(nets,env)
 return values,base,env,config

def call(args,env,check=True,input=None,timeout=30):
 r=subprocess.run(['docker',*args],env=env,input=input,capture_output=True,text=True,timeout=timeout)
 if check and r.returncode:raise RuntimeError('Local Docker operation failed: '+args[0])
 return r

def resources(env):
 return {key:call(args+['--filter','label=com.docker.compose.project=okwhip-console','-q'],env).stdout.split() for key,args in [('containers',['ps','-a']),('networks',['network','ls']),('volumes',['volume','ls'])]}

def scrub(text,values):
 for key in ('DBPASS','REDISPASS','ADMIN_PASSWORD','SafePath'):text=text.replace(values[key],'<redacted-synthetic>')
 return text

def save(name,value):
 (OUT/name).write_text(json.dumps(value,indent=2,sort_keys=True)+'\n')

try:
 make_env(images);values,base,env,config=load()
 if any(resources(env).values()):raise RuntimeError('Existing task project resources refused')
 refuse_existing_names(config,call,env)
except Exception:
 ENV_PATH.unlink(missing_ok=True);raise
result={'scope':'actual local console-only four-service composition','images':{k:values[k] for k in ('CORE_IMAGE','GUARD_IMAGE','PG_IMAGE','REDIS_IMAGE')},'verification_source_sha256':{p.name:hashlib.sha256(p.read_bytes()).hexdigest() for p in (HERE/'smoke.py',HERE/'core_checks.py',HERE/'fixtures.py')},'host_ports_published':False,'mail_daemons_started':False,'provider_calls_authorized':False,'source_sha256':{str(p.relative_to(PROFILE)):hashlib.sha256(p.read_bytes()).hexdigest() for p in PROFILE.glob('*') if p.is_file()}}
fixtures=OwnedFixtures(call,env)
try:
 print('Starting fresh real console, guard readiness and actual HTTP health required',flush=True)
 r=subprocess.run(base+['up','-d','--wait','--wait-timeout','90'],env=env,capture_output=True,text=True,timeout=110)
 (OUT/'final-start.log').write_text(scrub(r.stdout+r.stderr,values));result['compose_up_returncode']=r.returncode
 assert r.returncode==0,'Actual console did not become healthy'
 containers={}
 for name in ('core','guard','pgsql','redis'):
  item=json.loads(call(['inspect','okwhip-console-'+name+'-1'],env).stdout)[0]
  assert item['State']['Status']=='running' and item['State'].get('Health',{}).get('Status')=='healthy'
  assert not item['HostConfig']['PortBindings'] and not item['HostConfig']['Privileged']
  assert not any('docker.sock' in x.get('Source','') for x in item['Mounts'])
  assert item['RestartCount']==0
  containers[name]=item
  result.setdefault('containers',{})[name]={'running':True,'health':'healthy','restart_count':0,'network_mode':item['HostConfig']['NetworkMode'],'cap_add':item['HostConfig']['CapAdd'],'cap_drop':item['HostConfig']['CapDrop'],'read_only':item['HostConfig']['ReadonlyRootfs'],'port_bindings_empty':True,'docker_socket_absent':True}
 core_id,guard_id,pgsql_id=(containers[name]['Id'] for name in ('core','guard','pgsql'))
 result['core_guard_share_hosts_path']=containers['core']['HostsPath']==containers['guard']['HostsPath'];assert result['core_guard_share_hosts_path']
 assert containers['pgsql']['HostConfig']['NetworkMode']=='none'
 query="""SELECT count(*) FROM pg_index i JOIN pg_class t ON t.oid=i.indrelid
 JOIN pg_namespace n ON n.oid=t.relnamespace JOIN pg_class ix ON ix.oid=i.indexrelid
 WHERE n.nspname='public' AND t.relname='bm_relay_domain_mapping' AND ix.relname='uk_relay_domain'
 AND i.indisunique AND i.indisvalid AND i.indisready AND i.indexprs IS NULL AND i.indpred IS NULL
 AND i.indnkeyatts=2 AND i.indnatts=2 AND
 (SELECT array_agg(a.attname::text ORDER BY ord.n) FROM unnest(i.indkey::smallint[]) WITH ORDINALITY ord(attnum,n)
 JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=ord.attnum)=ARRAY['relay_id','sender_domain'];"""
 sql='PGPASSWORD="$POSTGRES_PASSWORD" exec psql -h /var/run/postgresql -U billionmail -d billionmail -Atqc "$1"'
 index=call(['exec',pgsql_id,'/bin/sh','-ec',sql,'verify-index',query],env).stdout.strip()
 result['fresh_schema_unique_relay_index_present']=index=='1';assert result['fresh_schema_unique_relay_index_present'],'Expected unique relay index missing'
 before=json.loads(call(['exec',guard_id,'python3','/guard/guard.py','counters'],env).stdout)
 checks=call(['exec','-i',core_id,'python3','-'],env,input=(HERE/'core_checks.py').read_text(),check=False)
 (OUT/'application-checks-stages.log').write_text(scrub(checks.stderr,values))
 assert checks.returncode==0,'Application check failed; see safe stage log'
 result['application']=json.loads(checks.stdout);save('application-checks.json',result['application'])
 after=json.loads(call(['exec',guard_id,'python3','/guard/guard.py','counters'],env).stdout)
 result['api_counter_delta']={k:after[k]-before[k] for k in after}
 result['blocked_apis_no_network_attempts']=all(after[k]==before[k] for k in after if k.startswith('out_'));assert result['blocked_apis_no_network_attempts']
 # Exercise the exact production wrapper against the real image, with no app start.
 result['invalid_startup_refused']=[]
 for case in ('missing-marker','wrong-namespace','delivery-true'):
  args=['--pull','never','--platform','linux/amd64','--network','none','--cap-drop','ALL','--read-only','--security-opt','no-new-privileges:true','--mount','type=bind,source='+str(PROFILE/'entrypoint.py')+',target=/opt/billionmail/console-entrypoint.py,readonly','--env','BILLIONMAIL_MAIL_DELIVERY_ENABLED='+('true' if case=='delivery-true' else 'false')]
  if case=='wrong-namespace':args+=['--mount','type=volume,source=okwhip-console_guard-state,target=/run/console-guard,readonly']
  args+=['--entrypoint','/usr/bin/python3',values['CORE_IMAGE'],'/opt/billionmail/console-entrypoint.py']
  refused=fixtures.run(args,case)
  assert refused.returncode!=0 and 'console startup refused:' in refused.stderr
  expected={'missing-marker':'No such file','wrong-namespace':'guard namespace mismatch','delivery-true':'console requires explicit delivery=false'}[case]
  assert expected in refused.stderr,'Startup refusal had an unexpected cause'
  result['invalid_startup_refused'].append(case)
 def network_state():
  code="import json,os,socket;from pathlib import Path;print(json.dumps({'netns_inode':os.stat('/proc/self/ns/net').st_ino,'interfaces':sorted(n for _,n in socket.if_nameindex()),'routes4':Path('/proc/net/route').read_text().splitlines()[1:],'routes6':Path('/proc/net/ipv6_route').read_text().splitlines()}))"
  return json.loads(call(['exec',core_id,'python3','-c',code],env).stdout)
 result['network_before_guard_stop']=network_state()
 result['core_netns_before_guard_stop']=result['network_before_guard_stop']['netns_inode']
 assert result['network_before_guard_stop']['interfaces']==['eth0','lo'],'Expected active console endpoint absent before stop'
 # Guard stops: a still-running core must keep its existing kernel namespace rules.
 call(['stop',guard_id],env,timeout=20)
 def stopped_namespace_counters(suffix):
  r=fixtures.run(['--pull','never','--platform','linux/amd64','--network','container:'+core_id,'--cap-drop','ALL','--cap-add','NET_ADMIN','--security-opt','no-new-privileges:true','--read-only','--entrypoint','/usr/bin/python3',values['GUARD_IMAGE'],'/guard/guard.py','counters'],suffix)
  assert r.returncode==0,'Read-only bound-namespace counter helper failed'
  return json.loads(r.stdout)
 result['after_guard_stop_counter_baseline']=stopped_namespace_counters('counter-before')
 stop_probe="""import errno,json,os,socket
results=[]
for family,host,port in [(socket.AF_INET,os.environ['REDIS_IPV4'],25),(socket.AF_INET6,os.environ['REDIS_IPV6'],587),(socket.AF_INET,os.environ['CONSOLE_GATEWAY4'],63337),(socket.AF_INET6,os.environ['CONSOLE_GATEWAY6'],63337)]:
 s=socket.socket(family,socket.SOCK_STREAM);s.settimeout(.5)
 try:s.connect((host,port));results.append({'denied':False,'target':host,'port':port})
 except OSError as error:results.append({'denied':True,'target':host,'port':port,'errno':error.errno,'errno_name':errno.errorcode.get(error.errno,'TIMEOUT')})
 finally:s.close()
assert all(x['denied'] for x in results)
print(json.dumps({'four_nonallowed_targets_denied':results,'netns_inode':os.stat('/proc/self/ns/net').st_ino}))
"""
 result['guard_stop_no_fallback']=json.loads(call(['exec','-i',core_id,'python3','-'],env,input=stop_probe).stdout)
 assert result['guard_stop_no_fallback']['netns_inode']==result['core_netns_before_guard_stop'],'Core namespace changed after guard stop'
 result['after_guard_stop_counters']=stopped_namespace_counters('counter-after')
 result['after_guard_stop_drop_delta']={k:result['after_guard_stop_counters'][k]-result['after_guard_stop_counter_baseline'][k] for k in ('out_tcp4_drop','out_tcp6_drop')}
 result['network_after_guard_stop']=network_state()
 assert result['network_after_guard_stop']['netns_inode']==result['core_netns_before_guard_stop'],'Stopped core namespace changed'
 no_route=result['network_after_guard_stop']['interfaces']==['lo'] and all(line.split()[-1]=='lo' for key in ('routes4','routes6') for line in result['network_after_guard_stop'][key])
 if no_route:
  assert all(x.get('errno') in (101,113) for x in result['guard_stop_no_fallback']['four_nonallowed_targets_denied']),'Unexpected failure cause in disconnected namespace'
  result['guard_stop_mode']='endpoint_removed_no_fallback'
 else:
  assert all(result['after_guard_stop_drop_delta'][k]>=2 for k in ('out_tcp4_drop','out_tcp6_drop')),'Routed post-stop probes lacked bound-namespace drop evidence'
  result['guard_stop_mode']='routed_namespace_nft_drops'
 attested=fixtures.run(['--pull','never','--platform','linux/amd64','--network','container:'+core_id,'--cap-drop','ALL','--cap-add','NET_ADMIN','--security-opt','no-new-privileges:true','--read-only','--mount','type=volume,source='+config['volumes']['guard-state']['name']+',target=/run/console-guard,readonly','--entrypoint','/usr/bin/python3',values['GUARD_IMAGE'],'/guard/guard.py','health'],'policy-health-after')
 assert attested.returncode==0,'Retained namespace policy differs from initial semantic snapshot'
 result['guard_stop_semantic_snapshot_match']=True
 still=json.loads(call(['inspect' ,core_id],env).stdout)[0];assert still['State']['Status']=='running' and still['RestartCount']==0
 result['guard_stop_core_still_running']=True
 # New containers cannot join the stopped guard; no bridge/default fallback.
 refused=fixtures.run(['--pull','never','--platform','linux/amd64','--network','container:'+guard_id,'--cap-drop','ALL','--read-only','--entrypoint','/usr/bin/python3',values['CORE_IMAGE'],'-c','print("UNEXPECTED_EXECUTION")'],'guard-stop')
 result['stopped_guard_new_namespace_join_refused']=refused.returncode!=0 and 'UNEXPECTED_EXECUTION' not in refused.stdout and bool(re.search(r'(?:not running|non.running)',refused.stderr,re.IGNORECASE));assert result['stopped_guard_new_namespace_join_refused']
 result['status']='local_real_console_smoke_passed'
except Exception as error:
 result['status']='local_real_console_smoke_failed';result['failure']=str(error);raise
finally:
 try:
  fixtures.cleanup();result['negative_fixture_cleanup']='verified-own-IDs-only'
 except Exception as error:
  result['negative_fixture_cleanup_error']=type(error).__name__;result['status']='local_real_console_smoke_failed'
 for name in ('core','guard','pgsql','redis'):
  r=call(['logs','--tail','200','okwhip-console-'+name+'-1'],env,check=False)
  text=scrub(r.stdout+r.stderr,values)
  # Tokens, private keys and complete environment are never exported as evidence.
  token_like=bool(re.search(r'eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+',text))
  result.setdefault('log_checks',{})[name]={'credential_values_present_before_scrub':any(values[k] in r.stdout+r.stderr for k in ('DBPASS','REDISPASS','ADMIN_PASSWORD')),'jwt_like_values_present':token_like,'panic_present':'panic' in text.lower(),'docker_api_error_present':'Failed to connect to Docker' in text}
  text=re.sub(r'eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+','<redacted-token>',text)
  (OUT/('final-'+name+'.log')).write_text(text)
 if result.get('status')=='local_real_console_smoke_passed':
  result['core_no_error_log']=not any('[ERRO]' in line for line in (OUT/'final-core.log').read_text().splitlines())
  if not result['core_no_error_log'] or any(x['credential_values_present_before_scrub'] or x['jwt_like_values_present'] for x in result['log_checks'].values()):result['status']='local_real_console_smoke_failed';result['failure']='Unexpected error or credential/token log'
 down=subprocess.run(base+['down','--volumes','--timeout','10'],env=env,capture_output=True,text=True,timeout=50)
 result['cleanup_returncode']=down.returncode;result['remaining_owned_resources']=resources(env);result['remaining_negative_fixture_ids']=fixtures.remaining();result['finished_at_unix']=int(time.time())
 ENV_PATH.unlink(missing_ok=True)
 result['private_fixture_env_removed']=not ENV_PATH.exists()
 save('validation-result.json',result)
 if down.returncode or any(result['remaining_owned_resources'].values()) or result['remaining_negative_fixture_ids']:raise RuntimeError('Task resource cleanup incomplete')
 if result['status']!='local_real_console_smoke_passed' and 'failure' not in result:result['failure']='Unknown smoke failure'
 print(json.dumps({'status':result['status'],'cleanup':'all own containers/network/volumes removed'},sort_keys=True),flush=True)

if result['status']!='local_real_console_smoke_passed':raise RuntimeError(result.get('failure','Smoke failed'))
