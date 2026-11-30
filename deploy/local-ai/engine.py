"""Freeze exactly one local Unix Docker endpoint; all calls use argv lists."""
import json,os,subprocess
from pathlib import Path

def execute(args,env=None,timeout=60):
 result=subprocess.run(args,env=env,capture_output=True,text=True,timeout=timeout)
 if result.returncode:raise RuntimeError('Local operation failed without exposing configuration: '+args[0])
 return result.stdout

def local_engine(values,state):
 env={'PATH':os.environ.get('PATH','/usr/bin:/bin'),'HOME':str(Path.home()),**values,'RUNTIME_ENV':str(state/'runtime.env'),'BROKER_TOKEN_PATH':str(state/'ai-broker-token'),'MASTER_KEY_PATH':str(state/'ai-master-key')}
 if 'DOCKER_CONFIG' in os.environ:env['DOCKER_CONFIG']=os.environ['DOCKER_CONFIG']
 host,context=os.environ.get('DOCKER_HOST',''),os.environ.get('DOCKER_CONTEXT','')
 if host and context:raise ValueError('ambiguous Docker host/context refused')
 endpoint=host if host else json.loads(execute(['docker','context','inspect']+([context] if context else []),env))[0]['Endpoints']['docker']['Host']
 if not endpoint.startswith('unix://') or not endpoint[7:].startswith('/'):raise ValueError('only one local Unix Docker endpoint permitted')
 env['DOCKER_HOST']=endpoint
 return env
