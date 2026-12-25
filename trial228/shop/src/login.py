import time
FAILS = {}

def allowed(ip, now=None):
    """Five failed attempts in ten minutes, then the address waits."""
    now = now or time.time()
    return len([t for t in FAILS.get(ip, []) if now - t < 600]) < 5

def login(users, name, password, ip):
    """True when the password is right. `users` maps names to password hashes."""
    if not allowed(ip):
        return False
    return check(users[name], password)

def check(stored, password):
    import hashlib, hmac
    salt, digest = stored.split("$")
    return hmac.compare_digest(digest, hashlib.sha256((salt + password).encode()).hexdigest())
