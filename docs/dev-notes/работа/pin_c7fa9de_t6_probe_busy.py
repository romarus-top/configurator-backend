# Проба С7/С4 (Т6 доводки 0.11.1): план из 20 камер и PATCH последней. Стенд: WEBUI=0 scripts/run2.sh; вывод — в заметке контракт-пин-c7fa9de-fail.md, раздел 3.
import json,urllib.request,time,random
B="http://127.0.0.1:18080"
def call(m,p,b=None,h={}):
    r=urllib.request.Request(B+p,method=m,data=json.dumps(b).encode() if b is not None else None,headers={"content-type":"application/json",**h})
    try:
        with urllib.request.urlopen(r) as x: return x.status,json.loads(x.read() or b"null")
    except urllib.error.HTTPError as e: return e.code,json.loads(e.read() or b"null")
cams=[u for u in call("GET","/units?kind=camera&limit=500")[1]["items"] if u.get("status",{}).get("link")!="offline" and not u.get("parentId")]
main=[u for u in cams if u["name"]=="Главный вход"][0]
others=[u for u in cams if u["uid"]!=main["uid"]][:19]+[main]
items=[{"uid":u["uid"],"patch":{"properties":{"short":u["properties"].get("short") or "x"}}} for u in others]
t=time.time()
s,op=call("POST","/operations",{"idempotencyKey":"key-%d"%random.randint(10**8,10**9),"items":items,"expectedVersions":{u["uid"]:u["version"] for u in others}})
print(len(others), s, op.get("state"), op.get("done"), op.get("code"), op.get("message"))
s2,p=call("PATCH","/units/"+main["uid"],{"properties":{"short":"1h"}},{"If-Match":'"%s"'%main["version"]})
print("patch",s2,p.get("code"),p.get("message"), round(time.time()-t,3))
if "id" in op:
    o=call("GET","/operations/"+op["id"])[1]; print(o["state"],o["done"])
print("versions", main["version"], call("GET","/units/"+main["uid"])[1]["version"])
