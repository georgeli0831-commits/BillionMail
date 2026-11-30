#!/usr/bin/env python3
"""Render actual fixed YAML locally; no Docker engine or container operations."""
import copy,json,os,subprocess,sys,tempfile,unittest
from pathlib import Path
from unittest.mock import patch
REPO=Path(__file__).resolve().parents[2];sys.path.insert(0,str(REPO/'deploy/local-ai'))
import private_state as state
import validate_config as profile
class ProfileTests(unittest.TestCase):
 def setUp(self):
  self.temp=tempfile.TemporaryDirectory();self.addCleanup(self.temp.cleanup);self.path=Path(self.temp.name).resolve()/'private'
  state.init(self.path,'synthetic/core@sha256:'+'a'*64);self.values,self.networks=state.load(self.path)
  env={'PATH':os.environ['PATH'],'HOME':str(Path.home()),**self.values,'DOCKER_HOST':'unix:///fixture/never-connect.sock','RUNTIME_ENV':str(self.path/'runtime.env'),'BROKER_TOKEN_PATH':str(self.path/'ai-broker-token'),'MASTER_KEY_PATH':str(self.path/'ai-master-key')}
  r=subprocess.run(['docker','compose','-p',state.PROJECT,'-f',str(profile.HERE/'compose.yaml'),'--env-file',str(self.path/'runtime.env'),'config','--format','json'],env=env,capture_output=True,text=True,timeout=30)
  self.assertEqual(r.returncode,0,'fixed Compose must render');self.config=json.loads(r.stdout)
 def check(self,c):
  metadata=json.dumps([{'Os':'linux','Architecture':'amd64','Config':{'Labels':{'org.okwhip.console-guard.policy':'console-v1','org.okwhip.local-ai.profile':'local-ai-v1'}}}])
  with patch.object(profile,'execute',return_value=metadata):profile.validate(c,self.values,self.path,{})
 def test_fixed_composition_valid(self):self.check(self.config)
 def test_privilege_exposure_and_storage_bypasses_refused(self):
  cases=[lambda c:c['services']['broker']['ports'][0].update(host_ip='0.0.0.0'),lambda c:c['services']['broker'].update(ports=[{'target':8088,'published':'8088'}]),lambda c:c['services']['guard'].update(ports=[{'target':80,'published':'4361','host_ip':'127.0.0.1','protocol':'tcp'}]),lambda c:c['services']['core'].update(cap_add=['NET_ADMIN']),lambda c:c['services']['pgsql'].update(network_mode='host'),lambda c:c['services']['broker'].update(networks={'egress':{}}),lambda c:c['services']['core']['environment'].update(BILLIONMAIL_MAIL_DELIVERY_ENABLED='true'),lambda c:c['services']['core']['volumes'].append({'type':'bind','source':'/var/run/docker.sock','target':'/var/run/docker.sock','read_only':True}),lambda c:c['services']['broker']['environment'].update(HTTP_PROXY='http://proxy.invalid'),lambda c:c['services']['broker'].update(command=['/bin/sh']),lambda c:c['services']['guard'].update(healthcheck={'disable':True}),lambda c:c['volumes']['core-conf'].update(driver_opts={'type':'none','device':'/','o':'bind'}),lambda c:c['networks']['isolated'].update(internal=False),lambda c:c['services'].update(postfix=copy.deepcopy(c['services']['redis'])),lambda c:c['services']['core'].update(tmpfs=['/etc:rw']),lambda c:c['services']['core']['environment'].update(HTTPS_PROXY='http://proxy.invalid'),lambda c:c['services']['broker']['environment'].update(BILLIONMAIL_LOCAL_UI_PORT='4362')]
  for index,mutate in enumerate(cases):
   c=copy.deepcopy(self.config);mutate(c)
   with self.subTest(case=index),self.assertRaises(ValueError):self.check(c)
 def test_arm_image_refused(self):
  with patch.object(profile,'execute',return_value=json.dumps([{'Os':'linux','Architecture':'arm64'}])),self.assertRaises(ValueError):profile.validate(self.config,self.values,self.path,{})
if __name__=='__main__':unittest.main(verbosity=2)
