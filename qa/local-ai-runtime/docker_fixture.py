"""Nonce-labelled fixture resources; only captured/recovered verified IDs removed."""
import json,re,secrets,subprocess
LABEL='org.okwhip.local-ai.qa'
class DockerFixture:
 def __init__(self,env):self.env=env;self.nonce=secrets.token_hex(12);self.containers=set();self.resources=[]
 def call(self,args,check=True,input=None,timeout=30):
  p=subprocess.run(['docker',*args],env=self.env,input=input,capture_output=True,text=True,timeout=timeout)
  if check and p.returncode:raise RuntimeError('owned local fixture operation failed: '+args[0])
  return p
 def create(self,args):
  r=self.call(['create','--label',LABEL+'='+self.nonce,*args]);cid=r.stdout.strip()
  if not re.fullmatch('[0-9a-f]{64}',cid):raise ValueError('invalid fixture ID')
  self.containers.add(cid);self.verify(cid);self.call(['start',cid]);return cid
 def verify(self,cid):
  item=json.loads(self.call(['inspect',cid]).stdout)[0]
  if item['Id']!=cid or (item['Config'].get('Labels') or {}).get(LABEL)!=self.nonce:raise ValueError('foreign container refused')
  return item
 def resource(self,kind,args):
  name='okwhip-local-ai-qa-'+self.nonce
  existing=self.call([kind,'inspect',name],check=False)
  if existing.returncode==0:raise ValueError('existing fixture resource name refused')
  self.resources.append((kind,name));self.call([kind,'create','--label',LABEL+'='+self.nonce,*args,name]);return name
 def cleanup(self):
  ids=set(self.call(['ps','-aq','--no-trunc','--filter','label='+LABEL+'='+self.nonce]).stdout.split())|self.containers
  removed=[]
  for cid in ids:
   self.verify(cid);self.call(['rm','-f',cid]);removed.append(cid)
  for kind,name in reversed(self.resources):
   found=self.call([kind,'inspect',name],check=False)
   if found.returncode:continue
   item=json.loads(found.stdout)[0]
   if (item.get('Labels') or {}).get(LABEL)!=self.nonce:raise ValueError('foreign resource refused')
   self.call([kind,'rm',name])
  remains=self.call(['ps','-aq','--no-trunc','--filter','label='+LABEL+'='+self.nonce]).stdout.split()
  if remains:raise ValueError('own fixture containers remain')
  return {'containers_removed':len(removed),'resources_removed':len(self.resources),'remaining_containers':remains}
