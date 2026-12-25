import html

def order_mail(name, lines):
    return "Hello " + html.escape(name) + "\n" + "\n".join(lines)
