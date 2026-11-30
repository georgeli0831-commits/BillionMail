"""Byte-only dual-stack TCP fixtures, never an SMTP implementation or provider."""
import http.server,json,socket,sys,threading,time
PORTS=(80,) if len(sys.argv)>1 and sys.argv[1]=='core' else (25,465,587,2525,443,62017,6379,8088)
counts={};lock=threading.Lock()
def listen(family,port):
 s=socket.socket(family,socket.SOCK_STREAM);s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
 if family==socket.AF_INET6:s.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,1)
 s.bind(('0.0.0.0' if family==socket.AF_INET else '::',port));s.listen()
 def loop():
  while True:
   connection,_=s.accept()
   with lock:counts[str(family)+':'+str(port)]=counts.get(str(family)+':'+str(port),0)+1
   connection.settimeout(.2)
   try:
    data=connection.recv(1024)
    if data.startswith(b'GET '):connection.sendall(b'HTTP/1.1 200 OK\r\nContent-Length: 5\r\nConnection: close\r\n\r\nstub\n')
   except OSError:pass
   finally:connection.close()
 threading.Thread(target=loop,daemon=True).start()
for family in (socket.AF_INET,socket.AF_INET6):
 for port in PORTS:listen(family,port)
class Stats(http.server.BaseHTTPRequestHandler):
 def log_message(self,*a):pass
 def do_GET(self):
  with lock:raw=json.dumps(counts).encode()
  self.send_response(200);self.end_headers();self.wfile.write(raw)
http.server.ThreadingHTTPServer(('127.0.0.1',18080),Stats).serve_forever()
