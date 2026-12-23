# Воспроизведение нативных опытов

Это диагностический режим для машины без Docker, а не замена проверки курсовых Compose-квот. Нужны Go 1.27, PostgreSQL с pg_stat_statements, Valkey 9 и k6. Запускать только на отдельном тестовом сервере, не на рабочей БД.

## Подготовка

В текущем окружении Go уже был в `<учебный проект>/.tools/go/bin`. Зависимости и собранные инструменты установлены в `<учебный проект>/tmp/system-design-*`. Отдельный PostgreSQL создан в tmp/system-design-pg, Valkey собран из тега 9.0.0, k6 из go.k6.io/k6@v1.4.2. Системные службы и другие БД не менялись.

`run.py` ожидает на 127.0.0.1:55439 отдельный PostgreSQL с пользователем study_hw1 без пароля (trust только localhost для этой тестовой БД), max_connections=60, shared_buffers=64MiB, shared_preload_libraries=pg_stat_statements. Valkey — 127.0.0.1:56379. Не переносить trust-конфигурацию на внешний сервер.
Стандартный бинарный каталог PostgreSQL на этой машине `/opt/homebrew/opt/postgresql@18/bin`; для другой установки задать HW1_PG_BIN_DIR. Каталог бинарников — HW1_BIN_DIR. Сам runner не устанавливает пакеты и не запускает PostgreSQL/Valkey.

## Сборка

Из корня репозитория:

```bash
export HW1_BIN_DIR="$PWD/native-bin"
mkdir -p "$HW1_BIN_DIR"
cd soldout
go build -o "$HW1_BIN_DIR/" ./cmd/soldout ./cmd/mailgw ./cmd/notifier ./tools/invariant-checker
go build -o "$HW1_BIN_DIR/trace-receiver" ../hw/hw1/native/trace-receiver.go
# k6 установить в этот же каталог либо скопировать существующий бинарник
a=$(command -v k6)
cp "$a" "$HW1_BIN_DIR/k6"
```

Сборка baseline без редактирования финального store.go, через overlay Go:

```bash
python3 - <<'PY'
import json
from pathlib import Path
source = Path('internal/booking/adapters/pg/store.go').resolve()
baseline = Path('../hw/hw1/evidence/baseline-store.go.txt').resolve()
Path('../hw/hw1/native/baseline-overlay.json').write_text(json.dumps({'Replace': {str(source): str(baseline)}}))
PY
go build -overlay=../hw/hw1/native/baseline-overlay.json -o "$HW1_BIN_DIR/soldout-baseline" ./cmd/soldout
# Промежуточный shared-код совпадает с финальным: индекс — отдельная миграция.
cp "$HW1_BIN_DIR/soldout" "$HW1_BIN_DIR/soldout-shared"
cd ..
```

`prepare` создаёт только новую hw1_template. После миграций удаляет из неё индекс оптимизации и ставит версию схемы 22, затем добавляет общую synthetic fixture в транзакции. Уже существующую template не удаляет — при повторном prepare будет ошибка, а не потеря данных.

## Прогоны

На свободном тестовом сервере, последовательно, без make test и других нагрузок:

```bash
python3 hw/hw1/native/run.py prepare
python3 hw/hw1/native/run.py baseline-new soldout-baseline
python3 hw/hw1/native/run.py shared-new soldout-shared
python3 hw/hw1/native/run.py optimized-new soldout index
```

Каждое имя создаёт отдельную БД hw1_<имя> из template; повтор имени запрещён PostgreSQL. Аргумент `index` применяет только SQL индекса 0023 в новой БД. Приложение идёт с MIGRATE_ON_START=false, чтобы baseline не получил финальный индекс автоматически. Полная make test отдельно проверяет миграции до 23.
Сервер приложения, mailgw, notifier и OTLP-приёмник runner останавливает сам. PostgreSQL и Valkey нужно остановить своим способом после работы. Базы и артефакты остаются для проверки.
Новые файлы сохраняются в evidence/: k6 JSON, профиль CPU, полный OTLP JSON, SQL-статистика, EXPLAIN и invariant-checker. Исходные данные каждого опыта одинаковы.

В ранней версии runner top-10 снимался после checker и содержал его агрегаты. В опубликованных top-5 они исключены отдельно, исходные файлы оставлены для проверки. При дальнейших опытах лучше снимать pg-top до checker. pg_stat_statements_reset действует глобально: никогда не запускать runner на сервере с чужими измерениями.

aayagzhov by LLM 🥷
