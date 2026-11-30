"""No application, credentials or mail bytes: connect-only matrix and GET health."""
import errno,json,os,socket,sys,urllib.request
PORTS=(25,465,587,2525,443,62017,6379,8088)
def connect(family,host,port):
 s=socket.socket(family,socket.SOCK_STREAM);s.settimeout(.3)
 try:s.connect((host,port));return {'connected':True}
 except OSError as error:return {'connected':False,'errno':error.errno,'reason':errno.errorcode.get(error.errno,'TIMEOUT')}
 finally:s.close()
mode=sys.argv[1];result={}
if mode=='matrix':
 rows=[]
 for role in ('REDIS','BROKER'):
  for family,v in ((socket.AF_INET,'4'),(socket.AF_INET6,'6')):
   for port in PORTS:rows.append({'role':role,'version':v,'port':port,**connect(family,os.environ[role+'_IPV'+v],port)})
 result={'rows':rows,'netns_inode':os.stat('/proc/self/ns/net').st_ino}
elif mode=='gateway':
 rows=[]
 for family,v in ((socket.AF_INET,'4'),(socket.AF_INET6,'6')):
  rows.append({'version':v,**connect(family,os.environ['CONSOLE_GATEWAY'+v],63337)})
 result={'rows':rows}
elif mode=='udp':
 rows=[]
 for family,host,port in ((socket.AF_INET,'127.0.0.11',53),(socket.AF_INET6,os.environ['BROKER_IPV6'],8088)):
  s=socket.socket(family,socket.SOCK_DGRAM);s.settimeout(.3)
  try:s.sendto(b'local-fixture-no-mail',(host,port));s.recv(32);rows.append(False)
  except OSError:rows.append(True)
  finally:s.close()
 result={'denied':rows}
elif mode=='http':
 client=urllib.request.build_opener(urllib.request.ProxyHandler({}));result={'status':client.open('http://'+sys.argv[2]+':80/health',timeout=2).status}
else:raise ValueError('unknown fixture action')
print(json.dumps(result,sort_keys=True))
