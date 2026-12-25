import csv

def orders_csv(orders, f):
    w = csv.writer(f, delimiter=";")
    w.writerow(["id", "date", "total"])
    for o in orders:
        w.writerow([o["id"], o["date"], o["total"]])
