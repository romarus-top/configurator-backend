# Проба Р9 (Т6 доводки 0.11.1): fixturePatch.reference.ruleActions + ntf.sms и POST /rules. Стенд: WEBUI=0 scripts/run2.sh; вывод — в заметке контракт-пин-c7fa9de-fail.md, раздел 3.
import json,urllib.request
B="http://127.0.0.1:18080"
def call(m,p,b=None):
    r=urllib.request.Request(B+p,method=m,data=json.dumps(b).encode() if b is not None else None,headers={"content-type":"application/json"})
    try:
        with urllib.request.urlopen(r) as x: return x.status,json.loads(x.read() or b"null")
    except urllib.error.HTTPError as e: return e.code,json.loads(e.read() or b"null")
ref=call("GET","/reference")[1]
SMS={"source":"ntf","action":"sms","fields":[{"id":"phone","schema":{"type":"string"}},{"id":"retries","optional":True,"schema":{"type":"integer"}}]}
print("reset",call("POST","/test/reset",{"fixture":"one-domain","freezeClock":False,"fixturePatch":{"reference":{"ruleActions":ref["ruleActions"]+[SMS]}}})[0])
print([ (a["source"],a["action"]) for a in call("GET","/reference")[1]["ruleActions"]][-3:])
rule={"name":"Проверка","enabled":True,"logOnly":False,"logOnlySince":None,"start":"manual","runMode":"manual","operatorMenu":False,"ratePerMinute":6,"windowSec":0,"runAt":None,"repeat":"skip","triggers":[],"conditions":[],"steps":[{"source":"ntf","action":"sms","phone":"+70000000000","retries":2}],"owner":"admin","purpose":"","serverId":None,"runAsRoleId":None,"allowChain":True}
print(json.dumps(call("POST","/rules",rule),ensure_ascii=False)[:700])
print("reset",call("POST","/test/reset",{"fixture":"one-domain","freezeClock":False})[0])
