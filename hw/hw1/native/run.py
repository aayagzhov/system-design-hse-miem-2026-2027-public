import os,subprocess,time,pathlib,urllib.request,json,signal,sys
repo=pathlib.Path(__file__).resolve().parents[3]; root=repo.parents[1]; app=repo/'soldout'; ev=repo/'hw/hw1/evidence'; bins=pathlib.Path(os.environ.get('HW1_BIN_DIR',root/'tmp/system-design-bin'))
pg=os.environ.get('HW1_PG_BIN_DIR','/opt/homebrew/opt/postgresql@18/bin')+'/'
dsn='postgres://study_hw1@127.0.0.1:55439/'
def sql(db,query):
 return subprocess.run([pg+'psql',dsn+db+'?sslmode=disable','-v','ON_ERROR_STOP=1','-Atc',query],capture_output=True,text=True,check=True).stdout

def start(name,args,extra):
 f=open(ev/(name+'.log'),'w');p=subprocess.Popen(args,env={**os.environ,**extra},stdout=f,stderr=subprocess.STDOUT);return p

def stop(p):
 p.send_signal(signal.SIGTERM)
 try:p.wait(timeout=10)
 except subprocess.TimeoutExpired:p.kill();p.wait()

def ready(url):
 for _ in range(100):
  try:
   if urllib.request.urlopen(url,timeout=1).status==200:return
  except Exception:time.sleep(.1)
 raise RuntimeError('not ready '+url)
base={'GOMAXPROCS':'2','GOMEMLIMIT':'256MiB','DB_MAX_CONNS':'30','DB_MIN_CONNS':'2','DB_ACQUIRE_TIMEOUT':'2s','VALKEY_ADDR':'127.0.0.1:56379','HTTP_ADDR':'127.0.0.1:18080','SEED_SEATS_PER_EVENT':'40000','OUTBOX_DELETE_AFTER_INSERT':'false','EVENTBUS_BUFFER':'40000','OTEL_TRACES_SAMPLER_ARG':'1','OTEL_NOISY_SAMPLER_ARG':'1','OTEL_EXPORTER_OTLP_ENDPOINT':'http://127.0.0.1:14317','LOG_LEVEL':'warn'}
if sys.argv[1]=='prepare':
 sql('postgres','CREATE DATABASE hw1_template')
 server=start('prepare',[str(bins/'soldout-baseline')],{**base,'DATABASE_URL':dsn+'hw1_template?sslmode=disable','OTEL_EXPORTER_OTLP_ENDPOINT':''})
 try:ready('http://127.0.0.1:18080/readyz')
 finally:stop(server)
 # Пересборка baseline из финальных исходников также встраивает миграцию 23.
 # Удаляем только индекс оптимизации из своей свежей template перед историей.
 sql('hw1_template','DROP INDEX IF EXISTS holds_sector_confirmed_idx')
 sql('hw1_template','UPDATE schema_migrations SET version=22, dirty=false')
 out=subprocess.run([pg+'psql',dsn+'hw1_template?sslmode=disable','-v','ON_ERROR_STOP=1','-f',str(repo/'hw/hw1/native/history.sql')],capture_output=True,text=True)
 (ev/'history-setup.txt').write_text(out.stdout+out.stderr)
 if out.returncode:raise RuntimeError('fixture setup failed')
 print('Prepared isolated template with 119000 historical paid orders.',flush=True)
else:
 stage=sys.argv[1]; binary=sys.argv[2]; assert stage.replace('-','_').replace('_','').isalnum(); db='hw1_'+stage.replace('-','_');sql('postgres','CREATE DATABASE '+db+' TEMPLATE hw1_template')
 if len(sys.argv)>3:sql(db,(app/'migrations/0023_price_sold_idx.up.sql').read_text())
 url=dsn+db+'?sslmode=disable'
 receiver=start(stage+'-receiver',[str(bins/'trace-receiver'),'-out',str(ev/(stage+'-traces.ndjson'))],{})
 mail=start(stage+'-mailgw',[str(bins/'mailgw')],{'GOMAXPROCS':'1','MAILGW_ADDR':'127.0.0.1:18090','MAILGW_DELAY_MS':'20','MAILGW_FAIL_RATE':'0'})
 server=start(stage+'-soldout',[str(bins/binary)],{**base,'DATABASE_URL':url,'MIGRATE_ON_START':'false','SEED_ON_START':'false'})
 notifier=None
 try:
  ready('http://127.0.0.1:18080/readyz');ready('http://127.0.0.1:18090/healthz')
  notifier=start(stage+'-notifier',[str(bins/'notifier')],{'GOMAXPROCS':'1','DATABASE_URL':url,'NOTIFIER_SOURCE':'outbox-poll','NOTIFIER_ADDR':'127.0.0.1:18091','MAILGW_URL':'http://127.0.0.1:18090','LOG_LEVEL':'warn','NOTIFIER_CONCURRENCY':'32'})
  ready('http://127.0.0.1:18091/healthz');sql(db,'SELECT pg_stat_statements_reset()')
  # Профиль CPU параллельно нагрузке.
  profile=subprocess.Popen(['/usr/bin/curl','-fsS','http://127.0.0.1:18080/debug/pprof/profile?seconds=8','-o',str(ev/(stage+'-cpu.pprof'))],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
  started=time.monotonic()
  with open(ev/(stage+'-k6.txt'),'w') as log:
   k=subprocess.run([str(bins/'k6'),'run','--summary-export',str(ev/(stage+'-summary.json')),str(app/'k6/dynamic-price.js')],env={**os.environ,'BASE_URL':'http://127.0.0.1:18080','K6_NO_USAGE_REPORT':'true','K6_NO_COLOR':'true'},stdout=log,stderr=subprocess.STDOUT)
  elapsed=time.monotonic()-started;profile.wait(timeout=12)
  # Дождаться delivery и проекции, затем проверить все I1-I8.
  for _ in range(100):
   if sql(db,"SELECT count(*) FROM outbox").strip()=='0':break
   time.sleep(.2)
  time.sleep(2)
  queries="""SELECT calls,round(total_exec_time::numeric,3),round(mean_exec_time::numeric,3),rows,query FROM pg_stat_statements WHERE dbid=(SELECT oid FROM pg_database WHERE datname=current_database()) AND query NOT LIKE '%pg_stat_statements%' AND query NOT LIKE '%invariants.%' ORDER BY total_exec_time DESC LIMIT 10"""
  (ev/(stage+'-pg-top.txt')).write_text(sql(db,queries))
  inv=subprocess.run([str(bins/'invariant-checker'),'-dsn',url,'-i5'],capture_output=True,text=True)
  (ev/(stage+'-invariants.txt')).write_text(inv.stdout+inv.stderr)
  (ev/(stage+'-explain.txt')).write_text(sql(db,"EXPLAIN (ANALYZE,BUFFERS) SELECT count(*) FROM holds WHERE event_id='10000000-0000-4000-8000-000000000001' AND sector_id='30000000-0000-4000-8000-0000000003e9' AND status='confirmed'"))
  (ev/(stage+'-run.json')).write_text(json.dumps({'k6_exit':k.returncode,'invariants_exit':inv.returncode,'wall_seconds':elapsed,'native_postgres':sql(db,'SELECT version()').strip(),'app_gomaxprocs':2,'app_gomemlimit':'256MiB','pool_max':30,'workload_vus':80,'workload_iterations':800,'history_paid_orders':119000},indent=2))
  print(stage,'k6 exit',k.returncode,'invariants',inv.returncode,'seconds',round(elapsed,2),flush=True)
 finally:
  if notifier:stop(notifier)
  stop(server);stop(mail);stop(receiver)
