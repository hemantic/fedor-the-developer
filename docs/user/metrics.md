# Метрики работы агентов

Каждый экземпляр пишет метрики своей работы в файл формата Prometheus. Fedor сам Prometheus не запускает, дашборд не ставит и сборщик не настраивает. Файл лежит на машине, сбор остаётся вам.

Это не сбор сигналов из Grafana. Grafana как источник задач описан в [настройке](configure.md). Здесь Fedor только отдаёт свои метрики наружу.

## Где лежит файл

У экземпляра:

```text
~/.fedor/<экземпляр>/metrics/current.prom
```

На машине копия всех экземпляров, чтобы сборщик смотрел в один каталог:

```text
~/.fedor/machine/metrics/<экземпляр>.prom
```

Файл переписывается целиком на каждом такте сервиса. Если сервис остановился, время в `dispatch_metrics_generated_unixtime` перестаёт обновляться.

Рядом лежат служебные файлы экземпляра: счётчики, журнал задач и журнал запусков. Для Prometheus нужен только `*.prom`.

Секреты, заголовки и тексты задач в метрики не попадают. Номер issue может быть меткой серии.

## Как читать файл

Имена метрик начинаются с `dispatch_`. У каждой серии есть метка `instance` с именем экземпляра. Gauge — текущее состояние. Counter только растёт и сохраняется после перезапуска сервиса. Полный список с типами и подписями также есть в самом файле: строки `# HELP` и `# TYPE`.

Общие метки:

| Метка      | Смысл                                                                                                                                                                                       |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `instance` | Имя экземпляра, `<репозиторий>-<хеш>`                                                                                                                                                       |
| `issue`    | Номер GitHub issue                                                                                                                                                                          |
| `phase`    | Фаза слота: `provisioning`, `plan`, `awaiting_approve`, `implement`, `publishing`, `awaiting_ci`, `review`, `landing`, `needs_input`, `awaiting_series`, `blocked`, `cleanup` или `unknown` |
| `owner`    | Кто держит слот: `sdk`, если диспетчер, `chat`, если задачу передали человеку                                                                                                               |
| `gate`     | Последний CI-гейт слота: `absent`, `pending`, `failed`, `green` или `unknown`                                                                                                               |
| `class`    | Класс сбоя CI: `own`, `inherited`, `infra` или `none`, если класс ещё неизвестен                                                                                                            |
| `prompt`   | Вид сессии harness: `plan`, `plan-revision`, `implement`, `resume`, `follow-up`, `fix-ci`, `fix-conflict`, `conflict`, `fix-prepush`, `release` или `unknown`                               |
| `stage`    | Этап завершённой сессии, обычно тот же вид, что `prompt`                                                                                                                                    |
| `model`    | Имя модели этой сессии или `unknown`                                                                                                                                                        |
| `kind`     | Для токенов: `input` или `output`. Для самопочинки: `agent` или `playbook`                                                                                                                  |
| `result`   | Исход такта, публикации или запуска самопочинки                                                                                                                                             |
| `step`     | Шаг такта, на котором случилась ошибка                                                                                                                                                      |
| `status`   | Для задач — корзина работы. Для очереди merge — статус элемента                                                                                                                             |
| `verdict`  | Вердикт здоровья: `progressing`, `idle_done`, `paused` или `degraded`                                                                                                                       |

Серия счётчика появляется после первого события с этой меткой. Gauge пишется всегда, кроме `dispatch_healthy` до первой проверки здоровья и `dispatch_graphql_nodes`, если у такта нет оценки.

## Жизнь сервиса

| Метрика                               | Тип     | Метки                 | Что показывает                                                                                                                            |
| ------------------------------------- | ------- | --------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `dispatch_up`                         | gauge   | `instance`            | `1`, если процесс сервиса жив, иначе `0`                                                                                                  |
| `dispatch_metrics_generated_unixtime` | gauge   | `instance`            | Unix-время последней записи файла. Перестаёт расти, когда сервис остановился                                                              |
| `dispatch_last_tick_unixtime`         | gauge   | `instance`            | Unix-время последнего завершённого такта. `0`, если такта ещё не было                                                                     |
| `dispatch_tick_age_seconds`           | gauge   | `instance`            | Секунды с последнего завершённого такта. `0`, если такта ещё не было                                                                      |
| `dispatch_tick_duration_seconds`      | gauge   | `instance`            | Длительность последнего такта в секундах                                                                                                  |
| `dispatch_ticks_total`                | counter | `instance`, `result`  | Завершённые такты. `result`: `ok`, `error`, `lock_skip` или `rate_limited`                                                                |
| `dispatch_tick_errors_total`          | counter | `instance`, `step`    | Ошибки шага такта. `step`: `fetch`, `reconcile`, `service`, `merge-queue`, `gc`, `status-comment`, `block`, `claim`, `tick` или `unknown` |
| `dispatch_healthy`                    | gauge   | `instance`            | `1`, если последний вердикт здоровья не `degraded`, иначе `0`. До первой проверки серии нет                                               |
| `dispatch_health_checks_total`        | counter | `instance`, `verdict` | Проверки здоровья по вердикту                                                                                                             |

## Паузы и GitHub

| Метрика                  | Тип   | Метки      | Что показывает                                                                                                    |
| ------------------------ | ----- | ---------- | ----------------------------------------------------------------------------------------------------------------- |
| `dispatch_rate_limited`  | gauge | `instance` | `1`, пока лимит GitHub ставит такты на паузу, иначе `0`                                                           |
| `dispatch_sdk_paused`    | gauge | `instance` | `1`, пока новые запуски harness на паузе после повторных сбоев инфраструктуры, иначе `0`. Имя метрики сохраняется |
| `dispatch_main_guard`    | gauge | `instance` | `1`, пока защита основной ветки в очереди merge останавливает забор задач, иначе `0`                              |
| `dispatch_graphql_nodes` | gauge | `instance` | Оценка стоимости GitHub GraphQL последнего такта. Серии нет, если оценки нет                                      |

## Работа экземпляра

| Метрика                      | Тип   | Метки                        | Что показывает                                                                                                                                                                                                                                            |
| ---------------------------- | ----- | ---------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dispatch_slots`             | gauge | `instance`, `phase`, `owner` | Число слотов в этой фазе и у этого владельца                                                                                                                                                                                                              |
| `dispatch_tasks`             | gauge | `instance`, `status`         | Задачи по корзине. `status`: `claimable`, `in_flight`, `awaiting_ci`, `needs_operator` или `landing`                                                                                                                                                      |
| `dispatch_in_flight`         | gauge | `instance`                   | Слоты, которые занимают место этого экземпляра                                                                                                                                                                                                            |
| `dispatch_in_flight_max`     | gauge | `instance`                   | Лимит мест этого экземпляра                                                                                                                                                                                                                               |
| `dispatch_claimable`         | gauge | `instance`                   | Открытые готовые задачи, которые ещё не взяты                                                                                                                                                                                                             |
| `dispatch_stall_slots`       | gauge | `instance`                   | Слоты, которые занимают место и давно не двигаются                                                                                                                                                                                                        |
| `dispatch_gate_slots`        | gauge | `instance`, `gate`           | Слоты по последнему CI-гейту                                                                                                                                                                                                                              |
| `dispatch_false_needs_input` | gauge | `instance`                   | Слоты с меткой ожидания человека, у которых CI уже зелёный, а причина ожидания — устаревшее сообщение о CI или исчерпанном бюджете повторов. Настоящее ожидание, например вопрос агента, зависимость серии или конфликт с основной веткой, сюда не входит |
| `dispatch_run_stale`         | gauge | `instance`                   | Сессии harness с устаревшим heartbeat                                                                                                                                                                                                                     |
| `dispatch_outcome_invalid`   | gauge | `instance`                   | Файлы результата слота, которые есть и не читаются                                                                                                                                                                                                        |
| `dispatch_git_bare`          | gauge | `instance`                   | `1`, если checkout экземпляра или рабочая копия очереди merge — bare-репозиторий, иначе `0`                                                                                                                                                               |

`needs_operator` считает слоты в `awaiting_approve`, `needs_input`, `awaiting_series`, `review` и `blocked`. `in_flight` считает слоты, которые занимают место: `provisioning`, `plan`, `implement`, `publishing` и `awaiting_ci`, кроме слота, переданного человеку.

## CI

| Метрика                        | Тип     | Метки                                | Что показывает                                                                                                                  |
| ------------------------------ | ------- | ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------- |
| `dispatch_awaiting_ci_seconds` | gauge   | `instance`, `issue`, `gate`, `class` | Сколько секунд слот этой задачи ждёт CI                                                                                         |
| `dispatch_ci_class_total`      | counter | `instance`, `class`                  | Сбои CI по классу: `own` — упало само изменение, `inherited` — так же уже падала основная ветка, `infra` — упала среда проверки |
| `dispatch_ci_watchdog_total`   | counter | `instance`                           | Сколько раз экземпляр повторно отправил ветку, потому что CI молчал дольше сторожевого интервала                                |

## Очередь merge

| Метрика                          | Тип   | Метки                | Что показывает                                                                                           |
| -------------------------------- | ----- | -------------------- | -------------------------------------------------------------------------------------------------------- |
| `dispatch_mq_items`              | gauge | `instance`, `status` | Элементы очереди по статусу: `queued`, `building`, `testing`, `conflict`, `failed`, `done` или `unknown` |
| `dispatch_mq_depth`              | gauge | `instance`           | Элементы, которые ещё ждут в очереди, статус `queued`                                                    |
| `dispatch_mq_oldest_age_seconds` | gauge | `instance`           | Возраст в секундах самого старого незавершённого элемента очереди или элемента, который сейчас вливается |

## Работа агента

| Метрика                             | Тип     | Метки                                         | Что показывает                                                                                                                                                                             |
| ----------------------------------- | ------- | --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `dispatch_launches_total`           | counter | `instance`, `prompt`                          | Запущенные сессии harness по виду сессии                                                                                                                                                   |
| `dispatch_rework_total`             | counter | `instance`, `issue`, `prompt`                 | Сессии, которые возвращают задачу в работу. `prompt`: `fix-ci`, `fix-conflict`, `resume`, `follow-up` или `plan-revision`                                                                  |
| `dispatch_run_active_seconds_total` | counter | `instance`, `stage`, `model`                  | Секунды завершённых сессий harness по этапу и модели                                                                                                                                       |
| `dispatch_tokens_total`             | counter | `instance`, `issue`, `stage`, `model`, `kind` | Токены модели, если harness их сообщил. `kind`: `input` или `output`                                                                                                                       |
| `dispatch_tokens_available`         | gauge   | `instance`                                    | `1`, если хотя бы один счётчик токенов уже записан, иначе `0`. Так видно, сообщает ли harness токены                                                                                       |
| `dispatch_publish_total`            | counter | `instance`, `result`                          | Попытки публикации. `result`: `ok`, `format-failed`, `prepush-failed`, `push-failed`, `pr-failed`, `vendor-infra-failed` или `unknown`                                                     |
| `dispatch_heal_launches_total`      | counter | `instance`, `kind`, `result`                  | Попытки самопочинки. `kind`: `playbook` или `agent`. `result`: `ok`, если playbook исправил находку, `spawned`, если сессия починки стартовала, `skipped`, если не стартовала, или `error` |

`dispatch_awaiting_ci_seconds`, `dispatch_rework_total` и `dispatch_tokens_total` несут номер issue. Остальные метрики остаются на уровне экземпляра.

## Как забрать в Prometheus

Prometheus сам файлы не читает. Обычно файл забирает node_exporter текстовым сборщиком или Grafana Alloy. Каталог машины уже собран для этого:

```text
~/.fedor/machine/metrics/
```

Пример для node_exporter:

```text
--collector.textfile.directory=/home/you/.fedor/machine/metrics
```

Дальше Prometheus скрейпит node_exporter как обычно. Дашборд, правила алертов и доставку уведомлений вы собираете сами. Отдельный дашборд недоступности harness и репозитория в текущих планах не задан: пока для этого есть `fedor status` и логи.

`fedor status --json` показывает то же состояние для агента. Файл Prometheus — для вашей системы наблюдения, а не замена статуса.
