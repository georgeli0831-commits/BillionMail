#!/usr/bin/env python3
import json,sys,unittest
from pathlib import Path
from unittest.mock import patch
sys.path.insert(0,str(Path(__file__).resolve().parents[2]/'deploy/local-ai'))
import ownership as owner
from private_state import PROJECT,OWNER_LABEL,PROFILE_LABEL,PROFILE
WHO='a'*32
class OwnershipTests(unittest.TestCase):
 def fixture(self,foreign=False):
  cfg={'volumes':{'core-conf':{'name':PROJECT+'_core-conf'}},'networks':{'isolated':{'name':PROJECT+'_isolated','ipam':{'config':[{'subnet':'172.29.253.0/24','gateway':'172.29.253.1'},{'subnet':'fd2a:7c19:36::/64','gateway':'fd2a:7c19:36::1'}]}}},'services':{}}
  labels={OWNER_LABEL:WHO,PROFILE_LABEL:PROFILE,'com.docker.compose.project':PROJECT,'com.docker.compose.volume':'core-conf'}
  item={'Name':PROJECT+'_core-conf','Driver':'local','Options':None,'Labels':{} if foreign else labels}
  return cfg,item
 def run_check(self,config,item):
  calls=[]
  def fake(args,env=None):
   calls.append(args)
   if args[1:3]==['volume','ls']:return item['Name']+'\n'
   if args[1:3]==['volume','inspect']:return json.dumps([item])
   if args[1:3]==['network','ls']:return ''
   raise AssertionError('unexpected metadata operation')
  try:
   with patch.object(owner,'execute',side_effect=fake):owner.preflight(config,{'OWNER_ID':WHO},[],{})
  finally:self.assertTrue(all(x[1] in ('volume','network','ps','inspect') for x in calls))
 def test_private_owned_persistent_volume_reused(self):
  config,item=self.fixture();self.run_check(config,item)
 def test_foreign_or_unlabelled_volume_never_reused(self):
  config,item=self.fixture(True)
  with self.assertRaises(ValueError):self.run_check(config,item)
 def test_owned_volume_host_bind_options_refused(self):
  config,item=self.fixture();item['Options']={'type':'none','device':'/','o':'bind'}
  with self.assertRaises(ValueError):self.run_check(config,item)
 def test_persisted_docker_network_keys_and_gateway(self):
  config,_=self.fixture();config['volumes']={}
  labels={OWNER_LABEL:WHO,PROFILE_LABEL:PROFILE,'com.docker.compose.project':PROJECT,'com.docker.compose.network':'isolated'}
  item={'Name':PROJECT+'_isolated','Driver':'bridge','Options':{},'Labels':labels,'Internal':True,'EnableIPv6':True,'IPAM':{'Config':[{'Subnet':'172.29.253.0/24','Gateway':'172.29.253.1'},{'Subnet':'fd2a:7c19:36::/64','Gateway':'fd2a:7c19:36::1'}]}}
  def fake(args,env=None):
   if args[1:3]==['volume','ls']:return ''
   if args[1:3]==['network','ls']:return item['Name']+'\n' if '--format' in args else ''
   if args[1:3]==['network','inspect']:return json.dumps([item])
   raise AssertionError('unexpected metadata operation')
  with patch.object(owner,'execute',side_effect=fake):
   owner.preflight(config,{'OWNER_ID':WHO},[],{})
   item['IPAM']['Config'][0]['Gateway']='172.29.253.2'
   with self.assertRaises(ValueError):owner.preflight(config,{'OWNER_ID':WHO},[],{})
 def test_wrong_existing_container_role_refused(self):
  labels={OWNER_LABEL:WHO,PROFILE_LABEL:PROFILE,'com.docker.compose.project':PROJECT,'com.docker.compose.service':'other'}
  with self.assertRaises(ValueError):owner.owned({'Config':{'Labels':labels}},WHO,'container','core')
if __name__=='__main__':unittest.main(verbosity=2)
