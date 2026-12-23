// V2: полный путь, уникальные места горячего сектора и проверка фиксированной цены.
import http from 'k6/http';
import exec from 'k6/execution';
import { check } from 'k6';
import { Rate, Counter } from 'k6/metrics';
import { BASE_URL, EVENT_ID, SEAT_MIN, uuid, join, hold, createOrder, pay, tickets } from './lib.js';
const serverErrors = new Rate('v2_server_errors');
const completed = new Counter('v2_completed');
http.setResponseCallback(http.expectedStatuses({ min: 200, max: 299 }));
export const options = {
 scenarios: { purchase: { executor:'shared-iterations', vus:Number(__ENV.V2_VUS || 80), iterations:Number(__ENV.V2_ITERATIONS || 800), maxDuration:'60s' } },
 thresholds: {
  v2_server_errors:['rate<0.01'], checks:['rate>0.99'], http_req_failed:['rate<0.01'],
  v2_completed:[`count>=${Number(__ENV.V2_ITERATIONS || 800)}`],
  'http_req_duration{name:hold}':['p(99)<300'],
  'http_req_duration{name:order}':['p(99)<500'],
  'http_req_duration{name:pay}':['p(99)<1000'],
  'http_req_duration{name:tickets}':['p(99)<500'],
 },
 summaryTrendStats:['avg','p(50)','p(95)','p(99)','max'],
};
function no5xx(r) { serverErrors.add(r.status === 0 || r.status >= 500); return r; }
export default function() {
 const user=uuid(); const token=join(user); if(!token) return;
 // Для сравнений нужна новая БД: 800 уникальных мест первого сектора.
 const h=no5xx(hold(user,token,SEAT_MIN+exec.scenario.iterationInTest));
 if(!check(h,{'hold 201':r=>r.status===201}))return;
 const snapshot=h.json();
 const o=no5xx(createOrder(user,[snapshot.id]));
 if(!check(o,{'order 201, цена из hold':r=>r.status===201&&r.json('amount_minor')===snapshot.price_minor}))return;
 const paid=no5xx(pay(o.json('id')));
 if(!check(paid,{'paid, цена сохранена':r=>r.status===200&&r.json('status')==='paid'&&r.json('amount_minor')===snapshot.price_minor}))return;
 const repeat=no5xx(pay(o.json('id')));
 check(repeat,{'повтор pay не меняет сумму':r=>r.status===200&&r.json('amount_minor')===snapshot.price_minor});
 const read=no5xx(http.get(`${BASE_URL}/v1/holds/${snapshot.id}`,{tags:{name:'hold_read'}}));
 check(read,{'снимок цены сохранён':r=>r.status===200&&r.json('price_minor')===snapshot.price_minor&&r.json('price_sold_count')===snapshot.price_sold_count});
 const t=no5xx(tickets(user));
 if(check(t,{'билет выдан':r=>r.status===200&&(r.json('tickets')||[]).length===1}))completed.add(1);
}
