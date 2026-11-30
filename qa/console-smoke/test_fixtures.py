#!/usr/bin/env python3
"""Pure mocks: cleanup never removes a foreign name or unverified container ID."""
import json,subprocess,unittest
from fixtures import LABEL,OwnedFixtures,refuse_existing_names
CID='a'*64
class Engine:
 def __init__(self,mode='owned'):
  self.mode=mode;self.calls=[];self.item=None;self.exists=False
 def call(self,args,env,check=True,**kwargs):
  self.calls.append(args)
  def result(code=0,out='',err=''):return subprocess.CompletedProcess(args,code,out,err)
  if args[0]=='create':
   if self.mode=='collision':return result(1,err='name already in use')
   self.exists=True;label=args[args.index('--label')+1].split('=',1)[1]
   self.item={'Id':CID,'Name':'/'+args[args.index('--name')+1],'Config':{'Labels':{LABEL:label if self.mode!='foreign-label' else 'foreign'}},'State':{'Status':'exited','ExitCode':1}}
   return result(out=CID+'\n')
  if args[0]=='ps':return result(out=CID+'\n' if self.exists and self.mode!='foreign-label' else '')
  if args[0]=='inspect':return result(out=json.dumps([self.item])) if self.exists else result(1)
  if args[0]=='start':
   if self.mode=='timeout':raise subprocess.TimeoutExpired(args,1)
   return result(1,err='network container is not running') if self.mode=='start-failure' else result(out='console startup refused: fixture\n')
  if args[0]=='rm':self.exists=False;return result()
  raise AssertionError('unexpected Docker command')
class FixtureTests(unittest.TestCase):
 def test_create_name_collision_never_removes_anything(self):
  e=Engine('collision');f=OwnedFixtures(e.call,{})
  self.assertEqual(f.run(['image'],'negative').returncode,1)
  self.assertFalse(any(c[0]=='rm' for c in e.calls))
 def test_wrong_label_never_removed(self):
  e=Engine('foreign-label');f=OwnedFixtures(e.call,{})
  with self.assertRaises(RuntimeError):f.run(['image'],'negative')
  self.assertFalse(any(c[0]=='rm' for c in e.calls))
 def test_owned_exit_cleanup_uses_captured_full_id(self):
  e=Engine();f=OwnedFixtures(e.call,{});r=f.run(['image'],'negative')
  self.assertEqual(r.returncode,1);self.assertEqual([c for c in e.calls if c[0]=='rm'],[['rm','-f',CID]])
  self.assertFalse(f.owned)
 def test_start_failure_still_removes_own_id(self):
  e=Engine('start-failure');f=OwnedFixtures(e.call,{})
  self.assertEqual(f.run(['image'],'negative').returncode,1)
  self.assertEqual([c for c in e.calls if c[0]=='rm'],[['rm','-f',CID]])
 def test_timeout_cleanup_and_outer_retry(self):
  e=Engine('timeout');f=OwnedFixtures(e.call,{})
  with self.assertRaises(subprocess.TimeoutExpired):f.run(['image'],'negative')
  f.cleanup();self.assertFalse(f.owned)
  self.assertEqual([c for c in e.calls if c[0]=='rm'],[['rm','-f',CID]])
 def test_outer_cleanup_recovers_labelled_create_timeout(self):
  e=Engine();f=OwnedFixtures(e.call,{})
  name='okwhip-console-'+f.nonce+'-negative';f.names.add(name)
  e.call(['create','--name',name,'--label',LABEL+'='+f.nonce,'image'],{})
  f.cleanup();self.assertEqual([c for c in e.calls if c[0]=='rm'],[['rm','-f',CID]])
class PreflightTests(unittest.TestCase):
 def check(self,existing):
  config={'volumes':{'pg-data':{'name':'okwhip-console_pg-data'}},'networks':{'isolated':{'name':'okwhip-console_isolated'}}}
  calls=[]
  def fake(args,env):
   calls.append(args)
   return subprocess.CompletedProcess(args,0,'\n'.join(existing.get(args[0],[])),'')
  try:return refuse_existing_names(config,fake,{})
  finally:self.assertTrue(all(c[0] in ('volume','network','ps') and '--filter' not in c for c in calls))
 def test_unlabelled_and_foreign_volume_names_refused(self):
  for provenance in ('unlabelled','foreign-labelled'):
   with self.subTest(provenance=provenance),self.assertRaises(RuntimeError):self.check({'volume':['okwhip-console_pg-data']})
 def test_unlabelled_and_foreign_network_names_refused(self):
  for provenance in ('unlabelled','foreign-labelled'):
   with self.subTest(provenance=provenance),self.assertRaises(RuntimeError):self.check({'network':['okwhip-console_isolated']})
 def test_foreign_container_name_refused(self):
  with self.assertRaises(RuntimeError):self.check({'ps':['okwhip-console-core-1']})
 def test_other_project_names_are_untouched(self):
  self.check({'volume':['another_pg-data'],'network':['another_isolated'],'ps':['another-core-1']})
if __name__=='__main__':unittest.main(verbosity=2)
