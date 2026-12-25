import time
FAILS = {}

def allowed(ip, now=None):
    """Five failed attempts in ten minutes, then the address waits."""
    now = now or time.time()
    return len([t for t in FAILS.get(ip, []) if now - t < 600]) < 5
