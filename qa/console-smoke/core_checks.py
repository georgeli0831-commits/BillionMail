"""Runs only through docker exec stdin inside the isolated, real core container."""
import hashlib,http.client,http.cookiejar,json,os,re,socket,ssl,sys,urllib.error,urllib.request
from pathlib import Path
expected_cert=ssl.PEM_cert_to_DER_cert(Path('/etc/ssl/mail/cert.pem').read_text())
tls=ssl.create_default_context(cafile='/etc/ssl/mail/cert.pem');tls.verify_flags|=ssl.VERIFY_X509_PARTIAL_CHAIN
class PinnedConnection(http.client.HTTPSConnection):
 def connect(self):
  super().connect()
  if self.sock.getpeercert(binary_form=True)!=expected_cert:
   self.close();raise ssl.SSLCertVerificationError('Local certificate pin mismatch')
class PinnedHandler(urllib.request.HTTPSHandler):
 def https_open(self,req):return self.do_open(PinnedConnection,req,context=tls)
jar=http.cookiejar.CookieJar();client=urllib.request.build_opener(urllib.request.ProxyHandler({}),PinnedHandler(),urllib.request.HTTPCookieProcessor(jar))
token=''
def request(path,payload=None):
 headers={'Accept':'application/json'}
 if payload is not None:headers['Content-Type']='application/json'
 if token:headers['Authorization']='Bearer '+token
 req=urllib.request.Request('https://127.0.0.1:443'+path,data=None if payload is None else json.dumps(payload).encode(),headers=headers)
 try:
  with client.open(req,timeout=5) as r:return r.status,r.read()
 except urllib.error.HTTPError as e:return e.code,e.read()
result={'every_tls_connection_verifies_local_trust_san_and_leaf_pin_before_request':True}
print('stage: safe-path',file=sys.stderr);status,body=request('/'+os.environ['SafePath']);result['safe_path_http']=status
print('stage: favicon',file=sys.stderr);status,body=request('/favicon.ico');result['favicon']={'http':status,'bytes':len(body),'sha256':hashlib.sha256(body).hexdigest()};assert status==200 and body
print('stage: index',file=sys.stderr);status,body=request('/');result['index']={'http':status,'bytes':len(body),'has_original_webpack_scripts':b'/static/js/index.' in body,'equals_packaged_index':body==Path('/opt/billionmail/core/public/dist/index.html').read_bytes(),'sha256':hashlib.sha256(body).hexdigest()};print(json.dumps({'index':result['index'],'cookies':[{'domain':c.domain,'secure':c.secure,'path':c.path,'name':c.name} for c in jar]}),file=sys.stderr);assert status==200 and body==Path('/opt/billionmail/core/public/dist/index.html').read_bytes() and b'id="root"' in body
for path in re.findall(rb'(?:src|href)="(/static/[^"?]+)',body)[:6]:
 status,content=request(path.decode());assert status==200 and content
 result.setdefault('served_assets',[]).append({'path':path.decode(),'http':status,'bytes':len(content),'sha256':hashlib.sha256(content).hexdigest()})
print('stage: login',file=sys.stderr);status,body=request('/api/login',{'username':os.environ['ADMIN_USERNAME'],'password':os.environ['ADMIN_PASSWORD']})
login=json.loads(body);token=login.get('data',{}).get('token','');result['login']={'http':status,'success':login.get('success'),'code':login.get('code'),'token_present':bool(token)};assert login.get('success') and token
checks=[('/api/domain_blocklist/check',{'a_record':'synthetic.invalid'}),('/roundcube/',None),('/rspamd/',None),('/api/postfix_queue/flush',{}),('/api/postfix_queue/flush_by_id',{'queue_ids':['synthetic-invalid']}),('/api/relay/test_connection',{'relay_host':'synthetic.invalid','relay_port':'587','auth_user':'synthetic-user','auth_password':'synthetic-never-transmit'}),('/api/batch_mail/task/send_test',{'addresser':'sender@example.invalid','recipient':'recipient@example.invalid','subject':'Synthetic blocked test','template_id':1}),('/api/batch_mail/task/resume',{'task_id':1}),('/api/settings/set_blacklist_alert_settings',{'name':'Synthetic','sender_email':'sender@example.invalid','smtp_password':'synthetic-never-transmit','smtp_server':'synthetic.invalid','smtp_port':587,'recipient_list':['recipient@example.invalid']})]
result['unavailable_routes']=[]
for path,payload in checks:
 print('stage: blocked '+path,file=sys.stderr);status,body=request(path,payload)
 try:data=json.loads(body);code=data.get('code');success=data.get('success')
 except (ValueError,AttributeError):code=None;success=None
 blocked=status==503 or code==503 and success is False
 result['unavailable_routes'].append({'path':path,'http':status,'application_code':code,'success':success,'blocked':blocked})
 assert blocked,'Blocked API did not reject: '+path
result['docker_socket_absent']=not Path('/var/run/docker.sock').exists() and not Path('/run/docker.sock').exists();assert result['docker_socket_absent']
result['redis_hosts_exact']=any(line.split()==[os.environ['REDIS_IPV4'],'redis'] for line in Path('/etc/hosts').read_text().splitlines());assert result['redis_hosts_exact']
result['mail_delivery_flag_false']=os.environ.get('BILLIONMAIL_MAIL_DELIVERY_ENABLED')=='false';assert result['mail_delivery_flag_false']
result['private_values_in_static_index']=any(os.environ[k].encode() in request('/')[1] for k in ('DBPASS','REDISPASS','ADMIN_PASSWORD'));assert not result['private_values_in_static_index']
print(json.dumps(result,sort_keys=True))
