"""Owner-only persistent local state; never print material or provider keys."""
import hashlib,ipaddress,json,os,re,stat
from pathlib import Path
PROJECT='okwhip-local-ai'
PROFILE='local-ai-v1'
OWNER_LABEL='org.okwhip.local-ai.owner'
PROFILE_LABEL='org.okwhip.local-ai.profile'
FIXED_IMAGES={
 'GUARD_IMAGE':'okwhip-console-guard@sha256:cc5fd0ff161d2ca22768697c98f5e306cc71625af93c7a9b88712a3a84dc91a5',
 'PG_IMAGE':'postgres@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73',
 'REDIS_IMAGE':'redis@sha256:7f7d30b7fdd09467bac58198a1f166dd69789d348d4fe859cccb20e0cf287fbe',
 'BROKER_IMAGE':'billionmail-core@sha256:a7fbab40d5f2d0c7a83133314f7a6f221012eb01342e8cf95e709d1b14b7dd23',
}
DEFAULTS={**FIXED_IMAGES,'CORE_IMAGE':'REPLACE_WITH_VERIFIED_NEW_CORE_DIGEST','DBNAME':'billionmail','DBUSER':'billionmail','ADMIN_USERNAME':'owner','BILLIONMAIL_HOSTNAME':'local.billionmail.invalid','HTTP_PORT':'80','HTTPS_PORT':'443','TZ':'Asia/Singapore','FAIL2BAN_INIT':'n','IP_WHITELIST_ENABLE':'false','BILLIONMAIL_MAIL_DELIVERY_ENABLED':'false','BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED':'true','BILLIONMAIL_AI_BROKER_TOKEN_FILE':'/run/secrets/ai-broker-token','BILLIONMAIL_AI_MASTER_KEY_FILE':'/run/secrets/ai-master-key','BILLIONMAIL_AI_BROKER_URL':'http://172.29.253.13:8088','CONSOLE_NET4':'172.29.253.0/24','CONSOLE_GATEWAY4':'172.29.253.1','CONSOLE_IPV4':'172.29.253.12','REDIS_IPV4':'172.29.253.11','BROKER_IPV4':'172.29.253.13','CONSOLE_NET6':'fd2a:7c19:36::/64','CONSOLE_GATEWAY6':'fd2a:7c19:36::1','CONSOLE_IPV6':'fd2a:7c19:36::12','REDIS_IPV6':'fd2a:7c19:36::11','BROKER_IPV6':'fd2a:7c19:36::13','BILLIONMAIL_OKWHIP_BM4_ENABLED':'true','BILLIONMAIL_OKWHIP_U1_ENABLED':'true','BILLIONMAIL_OKWHIP_U3_ENABLED':'true','BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED':'true','BILLIONMAIL_OKWHIP_U5_ENABLED':'true','BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED':'true','BILLIONMAIL_OKWHIP_W1_ENABLED':'true','BILLIONMAIL_OKWHIP_W2_ENABLED':'true'}
REQUIRED=set(DEFAULTS)|{'DBPASS','REDISPASS','ADMIN_PASSWORD','SafePath','OWNER_ID'}
IMAGE=re.compile(r'[A-Za-z0-9][A-Za-z0-9._/:\-]*@sha256:[0-9a-f]{64}')
def owner_path(path,directory=False):
 meta=path.lstat();mode=0o700 if directory else 0o600
 if meta.st_uid!=os.getuid() or stat.S_IMODE(meta.st_mode)!=mode or not (stat.S_ISDIR(meta.st_mode) if directory else stat.S_ISREG(meta.st_mode)):raise ValueError('state ownership or private mode invalid')
 return path

def write_new(path,data):
 fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
 with os.fdopen(fd,'wb') as stream:stream.write(data);stream.flush();os.fsync(stream.fileno())

def init(path,core_image):
 if not path.is_absolute() or path.parent.resolve()!=path.parent or path.exists() or path.is_symlink() or not IMAGE.fullmatch(core_image):raise ValueError('fresh absolute state path and immutable core image required')
 path.mkdir(mode=0o700);values={**DEFAULTS,'CORE_IMAGE':core_image,'OWNER_ID':os.urandom(16).hex(),'SafePath':os.urandom(12).hex()}
 for key in ('DBPASS','REDISPASS','ADMIN_PASSWORD'):values[key]=os.urandom(24).hex()
 token=os.urandom(32).hex().encode();master=os.urandom(32)
 write_new(path/'ai-broker-token',token);write_new(path/'ai-master-key',master)
 write_new(path/'runtime.env',''.join(k+'='+v+'\n' for k,v in values.items()).encode())
 state={'profile':PROFILE,'owner_id':values['OWNER_ID'],'token_sha256':hashlib.sha256(token).hexdigest(),'master_sha256':hashlib.sha256(master).hexdigest()}
 write_new(path/'state.json',(json.dumps(state,sort_keys=True)+'\n').encode())
 return values

def load(path):
 if not path.is_absolute() or path.resolve()!=path:raise ValueError('canonical absolute state path required')
 owner_path(path,True);state=json.loads(owner_path(path/'state.json').read_text());values={}
 allowed=REQUIRED
 for raw in owner_path(path/'runtime.env').read_text().splitlines():
  if not raw.strip() or raw.lstrip().startswith('#'):continue
  key,sep,value=raw.partition('=')
  if not sep or key in values or not re.fullmatch('[A-Za-z][A-Za-z0-9_]*',key) or key not in allowed and not re.fullmatch('BILLIONMAIL_OKWHIP_[A-Z0-9_]+',key):raise ValueError('unsupported runtime configuration structure')
  if value.strip()!=value or any(c in value for c in "$\\\"'\r\n") or any(p in value.upper() for p in ('REPLACE_','PLACEHOLDER','CHANGE_ME')):raise ValueError('unsafe or placeholder runtime configuration')
  values[key]=value
 if not REQUIRED.issubset(values):raise ValueError('required runtime configuration missing')
 if not re.fullmatch('[0-9a-f]{32}',values['OWNER_ID']) or state.get('owner_id')!=values['OWNER_ID'] or state.get('profile')!=PROFILE:raise ValueError('state owner/profile mismatch')
 for key in ('DBPASS','REDISPASS','ADMIN_PASSWORD'):
  if not re.fullmatch('[A-Za-z0-9_-]{24,128}',values[key]):raise ValueError('generated 24-128 character private passwords required')
 if len({values[k] for k in ('DBPASS','REDISPASS','ADMIN_PASSWORD')})!=3:raise ValueError('distinct private passwords required')
 for key in ('CORE_IMAGE','BROKER_IMAGE','GUARD_IMAGE','PG_IMAGE','REDIS_IMAGE'):
  if not IMAGE.fullmatch(values[key]):raise ValueError('immutable local images required')
 for key in ('DBNAME','DBUSER','HTTP_PORT','HTTPS_PORT','FAIL2BAN_INIT','IP_WHITELIST_ENABLE','BILLIONMAIL_MAIL_DELIVERY_ENABLED','BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED','BILLIONMAIL_AI_BROKER_TOKEN_FILE','BILLIONMAIL_AI_MASTER_KEY_FILE'):
  if values[key]!=DEFAULTS[key]:raise ValueError('fixed local safety configuration changed')
 if not re.fullmatch('[A-Za-z0-9_-]{12,64}',values['SafePath']) or not re.fullmatch('[A-Za-z0-9_-]{3,64}',values['ADMIN_USERNAME']):raise ValueError('invalid local account/path')
 networks=[]
 for version,prefix in ((4,24),(6,64)):
  suffix=str(version);net=ipaddress.ip_network(values['CONSOLE_NET'+suffix],strict=True)
  if net.version!=version or net.prefixlen!=prefix:raise ValueError('exact IPv4 /24 and IPv6 /64 required')
  if version==6 and not net.subnet_of(ipaddress.ip_network('fc00::/7')):raise ValueError('private IPv6 /64 required')
  if version==4 and not any(net.subnet_of(ipaddress.ip_network(x)) for x in ('10.0.0.0/8','172.16.0.0/12','192.168.0.0/16')):raise ValueError('private IPv4 /24 required')
  addresses=[ipaddress.ip_address(values[k+suffix]) for k in ('CONSOLE_GATEWAY','CONSOLE_IPV','REDIS_IPV','BROKER_IPV')]
  if len(set(addresses))!=4 or any(a not in net or a in (net.network_address,net.broadcast_address) for a in addresses):raise ValueError('invalid static local addresses')
  networks.append(net)
 if values['BILLIONMAIL_AI_BROKER_URL']!='http://'+values['BROKER_IPV4']+':8088':raise ValueError('exact internal broker endpoint required')
 for filename,digestkey,size,pattern in (('ai-broker-token','token_sha256',64,b'[0-9a-f]{64}'),('ai-master-key','master_sha256',32,None)):
  data=owner_path(path/filename).read_bytes()
  if len(data)!=size or pattern and not re.fullmatch(pattern,data) or hashlib.sha256(data).hexdigest()!=state.get(digestkey):raise ValueError('private file length or identity changed')
 return values,networks
