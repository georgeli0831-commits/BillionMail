#!/usr/bin/env python3
"""Attest local guard before the real core; no direct-network fallback."""
import hashlib,json,os,re,stat,sys
from pathlib import Path
STATE=Path('/run/local-ai-guard')
def private(path,size=None,pattern=None):
 item=path.lstat()
 if not stat.S_ISREG(item.st_mode) or item.st_mode&0o077:raise ValueError('private regular file required')
 data=path.read_bytes()
 if size is not None and len(data)!=size or pattern and not re.fullmatch(pattern,data):raise ValueError('invalid private material')
 return data
def semantic(value):
 if isinstance(value,list):return [semantic(x) for x in value if not isinstance(x,dict) or 'metainfo' not in x]
 if isinstance(value,dict):return {k:semantic(v) for k,v in value.items() if k not in ('handle','index','packets','bytes')}
 return value
try:
 if os.getenv('BILLIONMAIL_MAIL_DELIVERY_ENABLED')!='false' or os.getenv('BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED')!='true':raise ValueError('explicit local functional and delivery=false required')
 ready=json.loads(private(STATE/'ready.json'));expected=json.loads(private(STATE/'expected.json'))
 fields={'netns_inode','rules_sha256','generation','policy','delivery_enabled','broker_ipv4','broker_ipv6','broker_port'}
 if set(ready)!=fields or ready['policy']!='local-ai-v1' or ready['delivery_enabled'] is not False or ready['netns_inode']!=os.stat('/proc/self/ns/net').st_ino or not re.fullmatch('[0-9a-f]{32}',ready['generation']):raise ValueError('guard namespace/profile mismatch')
 digest=hashlib.sha256(json.dumps(semantic(expected),sort_keys=True,separators=(',',':')).encode()).hexdigest()
 if digest!=ready['rules_sha256'] or ready['broker_port']!=8088 or os.getenv('BILLIONMAIL_AI_BROKER_URL')!='http://'+ready['broker_ipv4']+':8088':raise ValueError('guard broker/snapshot mismatch')
 if os.getenv('BILLIONMAIL_AI_BROKER_TOKEN_FILE')!='/run/secrets/ai-broker-token' or os.getenv('BILLIONMAIL_AI_MASTER_KEY_FILE')!='/run/secrets/ai-master-key':raise ValueError('fixed private material paths required')
 private(Path('/run/secrets/ai-broker-token'),64,b'[0-9a-f]{64}')
 private(Path('/run/secrets/ai-master-key'),32)
 os.umask(0o077)
 for path in ('/opt/billionmail/conf','/opt/billionmail/conf/supplier','/opt/billionmail/conf/supplier/template','/opt/billionmail/conf/chat','/opt/billionmail/conf/askai','/opt/billionmail/conf/tokens_cache','/opt/billionmail/core/data','/opt/billionmail/core/logs','/opt/billionmail/core/template','/etc/ssl/mail'):
  target=Path(path)
  if target.is_symlink():raise ValueError('private directory symlink refused')
  target.mkdir(parents=True,exist_ok=True);target.chmod(0o700)
 os.chdir('/opt/billionmail/core');os.execv('/opt/billionmail/core/billionmail',['/opt/billionmail/core/billionmail'])
except Exception as error:
 print('Local AI startup refused: '+str(error),file=sys.stderr);sys.exit(1)
