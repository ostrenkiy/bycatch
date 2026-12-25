MAX_ITEMS = 50

def add(cart, sku, n=1):
    """Adds to the cart; a full cart is refused."""
    if sum(cart.values()) + n > MAX_ITEMS:
        raise ValueError("cart is full")
    cart[sku] = cart.get(sku, 0) + n
    return cart

def total(cart, prices):
    """In cents, so nothing is lost to rounding."""
    return sum(prices[s] * n for s, n in cart.items())
