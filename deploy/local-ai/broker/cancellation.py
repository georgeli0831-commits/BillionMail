"""Stop upstream reads even when it emits only ignored SSE heartbeats."""
import select
import socket
import threading
import time


class Cancellation:
    def __init__(self, peer, timeout=90):
        self.peer = peer
        self.deadline = time.monotonic() + timeout
        self.cancelled = threading.Event()
        self.finished = threading.Event()
        self.upstream = None
        self.upstream_socket = None
        self.thread = threading.Thread(target=self.watch, daemon=True)

    def start(self):
        self.thread.start()

    def check(self):
        if self.cancelled.is_set() or time.monotonic() >= self.deadline:
            self.cancelled.set()
            raise OSError('request cancelled or deadline exceeded')

    def watch(self):
        while not self.finished.wait(0.1):
            try:
                ready, _, _ = select.select([self.peer], [], [], 0)
                gone = bool(ready) and self.peer.recv(1, socket.MSG_PEEK) == b''
            except OSError:
                gone = True
            if gone or time.monotonic() >= self.deadline:
                self.cancelled.set()
                connection = self.upstream
                if connection is not None:
                    try:
                        active = self.upstream_socket or connection.sock
                        if active is not None:
                            active.shutdown(socket.SHUT_RDWR)
                    except OSError:
                        pass
                    connection.close()
                return

    def close(self):
        self.finished.set()
        if self.upstream is not None:
            self.upstream.close()
