#!/usr/bin/env python3
"""Start only the real, persistent loopback local AI profile; never delete data."""
import json,re,sys,urllib.request
from pathlib import Path
from engine import execute,local_engine
from private_state import init,load,owner_path,PROJECT,PROFILE
from ownership import owned,preflight
from validate_config import rendered

def service_ids(state,env):
 meta=json.loads(owner_path(state/'state.json').read_text())
 if meta.get('profile')!=PROFILE or not re.fullmatch('[0-9a-f]{32}',meta.get('owner_id','')):raise ValueError('invalid persistent owner identity')
 ids=execute(['docker','ps','-aq','--no-trunc','--filter','label=com.docker.compose.project='+PROJECT],env).split()
 items=json.loads(execute(['docker','inspect',*ids],env)) if ids else []
 for item in items:
  role=(item.get('Config',{}).get('Labels') or {}).get('com.docker.compose.service')
  if role not in {'core','guard','pgsql','redis','broker'} or item['Name'].lstrip('/')!=PROJECT+'-'+role+'-1':raise ValueError('unexpected local container name/role')
  owned(item,meta['owner_id'],'container',role)
 return items

def main():
 if len(sys.argv) not in (3,4):raise ValueError('usage: launch.py init /absolute/private/state immutable-core-ref | validate|up|stop|status /absolute/private/state')
 action=sys.argv[1];state=Path(sys.argv[2])
 if action=='init' and len(sys.argv)==4:
  init(state,sys.argv[3]);print('Private local state created; credentials remain only in the owner-only runtime.env.');return
 if action not in {'validate','up','stop','status'} or len(sys.argv)!=3:raise ValueError('unsupported local action/extra argument; overlays refused')
 if action in {'stop','status'}:
  if not state.is_absolute() or state.resolve()!=state:raise ValueError('canonical absolute state required')
  owner_path(state,True);env=local_engine({},state);items=service_ids(state,env)
  if action=='stop' and items:
   execute(['docker','stop','--time','15',*[x['Id'] for x in items]],env,timeout=100)
   print('Owned local services stopped; persistent volumes, keys and data retained.')
  else:print(json.dumps([{'service':x['Config']['Labels']['com.docker.compose.service'],'status':x['State']['Status'],'health':x['State'].get('Health',{}).get('Status')} for x in items]))
  return
 values,networks=load(state);env=local_engine(values,state);base,config=rendered(values,state,env)
 preflight(config,values,networks,env,for_start=action=='up')
 print('Local profile validated: UI127.0.0.1:4361, real private storage, mail blocked; provider operations require explicit UI actions.')
 if action=='up':
  execute(base+['up','-d','--force-recreate','--wait','--wait-timeout','120'],env,timeout=160)
  client=urllib.request.build_opener(urllib.request.ProxyHandler({}))
  with client.open('http://127.0.0.1:4361/favicon.ico',timeout=5) as response:
   if response.status!=200:raise ValueError('actual loopback UI health failed')
  print('Local services healthy at http://127.0.0.1:4361. No provider request or mail was sent by the launcher.')
if __name__=='__main__':
 try:main()
 except Exception as error:
  print('Local AI operation refused: '+str(error),file=sys.stderr);sys.exit(1)
