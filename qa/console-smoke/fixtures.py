"""Negative fixtures: nonce labels, captured IDs and verified ID-only cleanup."""
import json,re,secrets

LABEL='org.okwhip.console-smoke.run'

class OwnedFixtures:
 def __init__(self,call,env):
  self.call,self.env=call,env
  self.nonce=secrets.token_hex(12)
  self.names=set();self.owned={}
 def inspect(self,cid):
  r=self.call(['inspect',cid],self.env,check=False)
  return None if r.returncode else json.loads(r.stdout)[0]
 def verify(self,cid,item):
  if not re.fullmatch('[0-9a-f]{64}',cid) or item['Id']!=cid or item['Name'].lstrip('/') not in self.names or item['Config'].get('Labels',{}).get(LABEL)!=self.nonce:
   raise RuntimeError('Fixture ownership mismatch; refusing removal')
 def remaining(self):
  discovered=self.call(['ps','-aq','--no-trunc','--filter','label='+LABEL+'='+self.nonce],self.env).stdout.split()
  return sorted(set(discovered)|set(self.owned))
 def cleanup(self):
  # Also recover a create that timed out after the engine allocated its ID.
  discovered=self.call(['ps','-aq','--no-trunc','--filter','label='+LABEL+'='+self.nonce],self.env).stdout.split()
  for cid in set(discovered)|set(self.owned):
   item=self.inspect(cid)
   if item is None:
    self.owned.pop(cid,None);continue
   self.verify(cid,item)
   self.call(['rm','-f',cid],self.env)
   self.owned.pop(cid,None)
 def run(self,args,suffix):
  name='okwhip-console-'+self.nonce+'-'+suffix
  self.names.add(name)
  try:
   created=self.call(['create','--name',name,'--label',LABEL+'='+self.nonce,*args],self.env,check=False)
   if created.returncode:return created  # Caller verifies the precise refusal cause.
   cid=created.stdout.strip()
   if not re.fullmatch('[0-9a-f]{64}',cid):raise RuntimeError('Invalid created fixture ID')
   self.owned[cid]=name
   self.verify(cid,self.inspect(cid))
   result=self.call(['start','-a',cid],self.env,check=False)
   item=self.inspect(cid)
   self.verify(cid,item)
   if result.returncode==0 and item['State']['Status']=='exited':result.returncode=item['State']['ExitCode']
   return result
  finally:self.cleanup()

def refuse_existing_names(config,call,env):
 """Labels do not authorize reuse: every actual rendered name must be absent."""
 expected={
  'volumes':{item['name'] for item in config.get('volumes',{}).values()},
  'networks':{item['name'] for item in config.get('networks',{}).values()},
  'containers':{'okwhip-console-'+name+'-1' for name in ('core','guard','pgsql','redis')},
 }
 commands={'volumes':['volume','ls','--format','{{.Name}}'],'networks':['network','ls','--format','{{.Name}}'],'containers':['ps','-a','--format','{{.Names}}']}
 for kind in ('volumes','networks','containers'):
  existing=set(call(commands[kind],env).stdout.splitlines())
  if expected[kind]&existing:raise RuntimeError('Existing '+kind+' name refused, regardless of labels')
