#!/usr/bin/env python3
import importlib.util,os,stat,sys,tempfile,unittest
from pathlib import Path
from unittest.mock import patch
REPO=Path(__file__).resolve().parents[2];sys.path.insert(0,str(REPO/'deploy/local-ai'))
import private_state as state
import engine
IMAGE='synthetic/core@sha256:'+'a'*64
class StateTests(unittest.TestCase):
 def setUp(self):
  self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup);self.path=Path(self.temp.name).resolve()/'private';state.init(self.path,IMAGE)
 def edit(self,key,value):
  p=self.path/'runtime.env';lines=p.read_text().splitlines();p.write_text('\n'.join(key+'='+value if x.startswith(key+'=') else x for x in lines)+'\n')
 def test_fresh_state_is_private_random_and_stable(self):
  values,nets=state.load(self.path);self.assertEqual([x.prefixlen for x in nets],[24,64]);self.assertTrue(values['CORE_IMAGE']==IMAGE)
  self.assertTrue(len((self.path/'ai-broker-token').read_bytes())==64);self.assertTrue(len((self.path/'ai-master-key').read_bytes())==32)
  self.assertEqual(stat.S_IMODE(self.path.stat().st_mode),0o700)
  for name in ('runtime.env','state.json','ai-broker-token','ai-master-key'):self.assertEqual(stat.S_IMODE((self.path/name).stat().st_mode),0o600)
  before=(self.path/'ai-master-key').read_bytes();state.load(self.path);self.assertTrue(before==(self.path/'ai-master-key').read_bytes())
  with self.assertRaises(ValueError):state.init(self.path,IMAGE)
 def test_world_readable_env_and_symlink_key_refused(self):
  p=self.path/'runtime.env';p.chmod(0o644)
  with self.assertRaises(ValueError):state.load(self.path)
  p.chmod(0o600);key=self.path/'ai-master-key';key.rename(self.path/'saved');key.symlink_to(self.path/'saved')
  with self.assertRaises(ValueError):state.load(self.path)
 def test_changed_key_identity_refused(self):
  (self.path/'ai-master-key').write_bytes(os.urandom(32))
  with self.assertRaises(ValueError):state.load(self.path)
 def test_unsafe_configuration_refused(self):
  changes=[('CORE_IMAGE','core:latest'),('CONSOLE_NET4','172.29.253.0/25'),('CONSOLE_NET4','198.51.100.0/24'),('CONSOLE_NET6','2001:db8::/64'),('BROKER_IPV4','172.29.253.12'),('BILLIONMAIL_AI_BROKER_URL','http://127.0.0.1:8088'),('BILLIONMAIL_MAIL_DELIVERY_ENABLED','true')]
  original=(self.path/'runtime.env').read_text()
  for key,value in changes:
   (self.path/'runtime.env').write_text(original);self.edit(key,value)
   with self.subTest(key=key),self.assertRaises(ValueError):state.load(self.path)
 def test_dual_docker_environment_refused_without_commands(self):
  with patch.dict(os.environ,{'DOCKER_HOST':'unix:///fixture.sock','DOCKER_CONTEXT':'remote'}),patch.object(engine,'execute') as call:
   with self.assertRaises(ValueError):engine.local_engine({},self.path)
   call.assert_not_called()
 def test_remote_context_only_reads_metadata_and_refuses(self):
  metadata='[{"Endpoints":{"docker":{"Host":"ssh://remote.invalid"}}}]'
  with patch.dict(os.environ,{'DOCKER_HOST':'','DOCKER_CONTEXT':'remote'}),patch.object(engine,'execute',return_value=metadata) as call:
   with self.assertRaises(ValueError):engine.local_engine({},self.path)
   self.assertEqual(call.call_count,1)
 def test_one_local_endpoint_frozen(self):
  with patch.dict(os.environ,{'DOCKER_HOST':'unix:///fixture.sock','DOCKER_CONTEXT':''}),patch.object(engine,'execute') as call:
   env=engine.local_engine({},self.path);self.assertTrue(env['DOCKER_HOST']=='unix:///fixture.sock');self.assertNotIn('DOCKER_CONTEXT',env);call.assert_not_called()
if __name__=='__main__':unittest.main(verbosity=2)
