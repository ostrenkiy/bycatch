def refund(order, stripe):
    # no check whether the order was refunded before
    stripe.refund(order["charge"])
    order["state"] = "refunded"
