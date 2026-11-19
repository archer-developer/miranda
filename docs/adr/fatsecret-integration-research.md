# FatSecret как второй сервис учёта питания — исследование

> Статус: **отложено** (2026-11-08). Ничего не реализовано, код не писался —
> только исследование API и проверка вживую на реальных ключах и реальном
> аккаунте. Причина остановки: на бесплатном тарифе API нет полноценного
> поиска по региональной (русской/белорусской) базе продуктов — см.
> «Результаты проверки» ниже. Вернуться, если появится доступ к Premier
> (или Premier Free с локализацией BY/RU), либо если устроит поиск только по
> собственным «недавним/частым» продуктам пользователя.

## Задача

Не замена YAZIO, а **второй сервис рядом с ним**: Саша (`archer`) ведёт
дневник питания в FatSecret (бесплатное мобильное приложение — в нём все
нужные продукты есть), Аня (`anna`) остаётся на YAZIO
(`../miranda-yazio`). Нужен MCP-сервер `miranda-fatsecret` с тем же
паттерном записи еды, что и у miranda-yazio.

## Как сейчас используется YAZIO (логи прода, 30 дней до 2026-11-08)

Вызовы тулов (`journalctl --user -u miranda-yazio`):

| Тул | Вызовов |
|---|---|
| `search_products` | 479 |
| `add_consumed_item` | 444 |
| `get_product` | 109 |
| `get_consumed_items_range` | 95 |
| `remove_consumed_item` | 48 |
| `get_daily_summary` | 39 |
| рецепты (`list`/`create`/`delete`) | 5 за всё время |

Типовые сценарии (из `logs/llm.log`, модель — `gemini-lite`):

- **Список блюд одним сообщением**: «Запиши на ужин 3 л светлого пива, 300 г
  карпаччо, 100 г говядины святочной, 20 г ветчины Natura, 20 г сухариков
  Хрустим» → `load_tool_group` → 5 параллельных `search_products` → 5
  параллельных `add_consumed_item` → «Записала». Почти всегда сразу в граммах.
- **Бытовые единицы**: «два кусочка хлеба фитнес», «батончик Qwikler» →
  `get_product` → пересчёт по servings в граммы.
- **Белорусские бренды на русском**: Савушкин, Брест-Литовск, Депи,
  Гродфуд, Andy Pins, Хрустим, Петруха, Natura. Поиск часто пустой —
  модель переформулирует запрос по 3–5 раз.
- **Своя калорийность**: «карпаччо калорийность 140», «400 г шарлотки, 600
  ккал» — сейчас записывается приблизительно (ближайший продукт из поиска).
- **Исправления**: «замени ветчину на балерон», «петрушку удали» →
  remove + add.
- **Копирование**: «скопируй вчерашнюю кашу на сегодняшний завтрак».
- **Сводки**: «сколько осталось КБЖУ и что съесть» (нужны цели), «сколько я
  съел белка», «какие вчера были котлеты».
- **Запись за другого**: Аня записывает ужин Саше → параметр `user`
  обязателен.

Аномалии по группе `yazio` (`logs/anomalies/`) — все на стороне Miranda, к
выбору сервиса отношения не имеют: повторный `load_tool_group{"group":"yazio"}`
2–5 раз за ход; выдуманные тулы (`get_consumed_items`, `load_day_log`);
`user="unknown"`.

## FatSecret Platform API — что есть по документации

Документация: https://platform.fatsecret.com/docs/guides

| Нужно | Метод | Тариф |
|---|---|---|
| Поиск | `foods.search` v1…v6 | v1 — Basic; v2+ на практике — нет (см. ниже) |
| Детали продукта | `food.get` (servings: `serving_id`, `metric_serving_amount` g/ml, КБЖУ на порцию) | Basic — только для US-продуктов (см. ниже) |
| Запись | `food_entry.create(food_id, food_entry_name, serving_id, number_of_units, meal, date)` | Basic, OAuth 1.0 delegated |
| Правка / удаление | `food_entry.edit`, `food_entry.delete` | Basic |
| Чтение дня | `food_entries.get(.v2)` — записи сразу с КБЖУ | Basic |
| Итоги месяца | `food_entries.get_month(.v2)` — КБЖУ по дням | Basic |
| Копирование дня / приёма пищи | `food_entries.copy(from_date, to_date, meal?)` | Basic |
| Недавние / частые / избранное | `foods.get_recently_eaten`, `foods.get_most_eaten`, `foods.get_favorites` (+ `.v2`) | Basic |
| Сохранённые блюда (аналог рецептов) | `saved_meal.*`, `food_entries.copy_saved_meal` | Basic |
| Регион / язык (`region`, `language`) | параметры поиска | **Premier** |
| Свой продукт (`food.create`) | | **Premier** |
| NLP / распознавание фото | | Premier + платное дополнение |
| Цели по КБЖУ | **нет в API** (есть только `weight.update`) | — |

Особенности:

- `date` — **число дней с 1970-01-01** (считать в `Europe/Minsk`, не UTC).
- `meal`: `breakfast` / `lunch` / `dinner` / `other` (YAZIO-шный `snack` →
  `other`). В ответе приходит с заглавной (`"Other"`).
- Запись идёт **порциями** (`serving_id` + `number_of_units`), а не
  граммами — пересчёт граммов в порции придётся делать сервису.
- `food_entry_name` — свободный текст от клиента, хранится как передали
  (можно писать по-русски).

### Тарифы (https://platform.fatsecret.com/api-editions)

- **Basic** — бесплатно, 5000 вызовов в день, только US-база, сразу после
  регистрации. Для одного пользователя с запасом (YAZIO сейчас ~40
  вызовов/день на двоих).
- **Premier Free** — бесплатно, но по заявке с верификацией: стартапы (<$1M
  выручки и инвестиций), НКО, студенты; обязательна атрибуция.
  Международные базы — «по сниженной цене», т.е. видимо платно.
- **Premier** — цена по запросу, 62+ стран, без атрибуции.

### Авторизация

- **OAuth 2.0** (Client ID/Secret, `https://oauth.fatsecret.com/connect/token`,
  `client_credentials`) — только публичные методы (поиск, `food.get`),
  **без доступа к дневнику**. Требует белого списка IP в «Generate / View
  API Keys → IP Restrictions». Применяется **с задержкой ~20 минут**
  (проверено). Наш внешний IP (и прод-сервер `archer@miranda`, и рабочая
  машина выходят через него): `34.187.34.148` — уже добавлен.
- **OAuth 1.0** (Consumer Key/Secret, HMAC-SHA1) — и публичные методы
  (2-legged, без токена), и delegated-доступ к профилю (3-legged). **Белый
  список IP не нужен** (проверено).
- **3-legged flow**:
  1. `POST https://authentication.fatsecret.com/oauth/request_token`,
     `oauth_callback=oob` → `oauth_token` + `oauth_token_secret`.
  2. Пользователь открывает
     `https://authentication.fatsecret.com/oauth/authorize?oauth_token=…`,
     логинится своим аккаунтом из мобильного приложения, получает числовой
     verifier-код.
  3. `GET https://authentication.fatsecret.com/oauth/access_token` с
     `oauth_verifier`, подпись ключом `consumer_secret&request_token_secret`
     → постоянные `oauth_token` + `oauth_token_secret` (про истечение в
     документации ничего нет).
  - В мае 2026 на форуме жаловались на 403 от Cloudflare на `request_token`
    (https://groups.google.com/g/fatsecret-platform-api/c/9o8uxf-N5TA) — там
    использовали `www.fatsecret.com/oauth`. С `authentication.fatsecret.com`
    у нас **проходит** (HTTP 200, `oauth_callback_confirmed=true`).
- Альтернатива 3-legged — `profile.create`/`profile.get_auth`: профиль без
  аккаунта fatsecret.com, данные видны только через API (не в приложении).
  Для нашего сценария не подходит — Саша ведёт дневник в приложении.

Ключи лежат в `.env` Miranda (значения в git не попадают):
`FAT_SECRET_CLIENT_ID`, `FAT_SECRET_CLIENT_SECRET` (OAuth 2.0),
`FAT_SECRET_OAUTH1_KEY`, `FAT_SECRET_OAUTH1_SECRET` (OAuth 1.0). Access-токен
аккаунта `archer`, полученный при проверке, сохранялся только во временной
папке сессии Claude Code и **не сохранён** — при возобновлении работы
повторить 3-legged flow (минута, нужен только код из браузера).

## Результаты проверки (2026-11-08, ключ Basic)

### Поиск — главный блокер

Запросы из реальных логов, `foods.search` v1 (одинаково через OAuth 1.0 и
OAuth 2.0):

| Запрос | Результат |
|---|---|
| `chicken soup` | 777 (Chicken Soup 31 ккал/100 г) |
| `borscht` | 3 (Beet Soup (Borscht), Russian Style Borscht (Gold's)…) |
| `persimmon` | 10 (Persimmon 70 ккал/100 г) |
| `борщ`, `борщ на курице`, `хурма`, `хлеб фитнес`, `творог Савушкин`, `кефир Депи`, `сухарики Хрустим` | **0** |
| `Andy pins`, `ветчина Natura` | мусор из US-базы (грейпфрут, «Pure & Natura Orange Juice») |

- `region=RU`/`BY` + `language=ru` в v1 **молча игнорируются** (`борщ` → 0).
- `server.api` с `method=foods.search.v2…v6` → `error 10: Unknown method`.
- URL-вариант `/rest/foods/search/v3` через OAuth 1.0 → `API was not
  resolved`; через OAuth 2.0 → `error 14: Missing scope: scope 'premier'`.
- Токен OAuth 2.0 со `scope=localization` или `scope=premier` →
  `invalid_scope`.

**Вывод: на Basic общий поиск = только US-база на английском.** То, что в
мобильном приложении есть все белорусские продукты, к API отношения не
имеет — приложение использует региональную базу, API без Premier её не
отдаёт.

### Дневник и личные списки — работают с региональными продуктами

- `foods.get_recently_eaten` — 19 продуктов, `foods.get_most_eaten` — 16, с
  русскими названиями и брендами: «Вермишель с Грибами (Роллтон)»,
  «Кабаносы (Петруха)», «Хлеб «Фитнес» с Морковью (Слуцкий Хлебозавод)»,
  «Мороженое Султан (Минский Хладокомбинат 2)», «Продукт из Мяса Индейки
  (Островецкое)», «Сосиски из Индейки с Сыром (Мясная Почта)»…
  `foods.get_favorites` — пусто (в приложении избранного нет).
- В элементе списка есть `food_id`, `serving_id`, `number_of_units`
  (последнее использованное количество), `food_type`, `food_url` — **но нет
  КБЖУ и веса порции**. Пример:
  `{"brand_name":"Роллтон","food_id":"26106643","food_name":"Вермишель с Грибами","food_type":"Brand","food_url":"https://foods.fatsecret.com/calories-nutrition/by/Роллтон/Вермишель-с-Грибами/100г","number_of_units":"0.600","serving_id":"24132847"}`.
  У generic-продуктов вес виден в URL: `…?portionid=321558&portionamount=100.000`.
- `food.get` (v1…v5) по региональному `food_id` → `error 106: Invalid ID`
  (с `region=BY` тоже). Для US-продуктов (`3094` Boiled Egg) работает.
- **`food_entry.create` с региональным `food_id` + `serving_id` из списка —
  работает.** Тестовая запись (0.01 порции Роллтона, `other`, сегодня) →
  `food_entry_id`; `food_entries.get.v2` вернул её с посчитанными сервером
  КБЖУ (`calories: 4, protein: 0.08, fat: 0.19, carbohydrate: 0.52`) и нашим
  русским `food_entry_name`; `food_entry.delete` → `success: 1`; дневник за
  день снова пуст.
- Дневник за 2026-11-07/08 и `get_month` — пусто (давно не вёл).

### Нерешённое: граммы для региональных продуктов

API не говорит, сколько граммов в порции регионального продукта. Варианты:
1. Парсить вес из `food_url` (`/100г`, `portionamount=…`) — проверить на
   15–20 продуктах, насколько надёжно.
2. Один раз узнать КБЖУ порции через временную запись + чтение + удаление
   (как в тесте), закэшировать по `(food_id, serving_id)`.
3. Брать из прошлых записей дневника (`food_entries.get` даёт КБЖУ записи и
   `number_of_units`).
4. Если вес не определился — спрашивать пользователя.

## Набросок дизайна (если вернёмся)

Сервис `miranda-fatsecret` из `../miranda-service-skeleton`, той же формы,
что miranda-yazio: `config`/`envfile`/`httpserver`/`mcpserver`,
`map[user]Client` + `resolveClient`, тулы с обязательным `user`, sentinel-
ошибки, `make check`, `systemd --user`, свой порт (8788–8791 заняты).

- `internal/fatsecret`: подпись OAuth 1.0 (своя, ~100 строк, или
  `github.com/dghubble/oauth1` — MIT, без cgo); token store
  `token-<user>.json` (0600); CLI `miranda-fatsecret auth <user>` (oob-flow
  из раздела выше); кэш продуктов; даты в днях с эпохи в `Europe/Minsk`.
- Тулы — **те же имена и входы, что у miranda-yazio**, чтобы поведение
  модели переносилось:
  - `search_products` — сначала recently/most eaten/favorites с фильтром по
    подстроке на стороне сервиса, затем `foods.search` v1 (в описании тула —
    «для простых продуктов попробуй английское название»).
  - `get_product` — `food.get` (только US) / данные из личных списков.
  - `add_consumed_item(user, product_id, amount_grams, meal_type, date)` —
    сервис сам выбирает порцию и считает `number_of_units`; опционально
    `serving_id` + `quantity`. Возвращать **название и ккал**, не голый ID.
  - `remove_consumed_item` → `food_entry.delete`; новый
    `update_consumed_item` → `food_entry.edit`; новый `copy_meal` →
    `food_entries.copy`.
  - `get_consumed_items_range` → `food_entries.get` по дням (КБЖУ уже в
    ответе — проще, чем в YAZIO); `get_daily_summary` — цели из конфига
    сервиса (`fatsecret.users[].goals`), API целей нет.
  - Рецепты не переносить (5 вызовов за всё время); при необходимости —
    saved meals.
  - Своя калорийность — только с Premier (`food.create`); без него —
    ближайший продукт и честно сказать об этом пользователю.
- Новый белорусский продукт: один раз добавить в мобильном приложении
  (поиск/штрихкод) → он попадает в «недавние» → дальше Miranda его видит.

### Сосуществование с YAZIO в Miranda

Риск — `gemini-lite` перепутает сервисы (по логам `user` она уже путает):
1. Убрать `archer` из `yazio.users` miranda-yazio — ошибочный вызов yazio для
   Саши вернёт ошибку, а не запишет в старый дневник.
2. В описаниях групп в `config/mcp.yaml` явно указать, чей сервис («Питание
   Ани (YAZIO)…», «Питание Саши (FatSecret)…»).
3. Надёжнее всего — новое поле `users: [...]` у `config.MCPServer`: ленивая
   группа видна только перечисленным пользователям (правка в
   `availableTools`/`load_tool_group` + тест). Ход «Аня записывает Саше» —
   пускать обе группы по правилу «группа сервиса того, за кого пишем».
4. Обновить `internal/prompts/system_prompt.md` (раздел про ленивые группы),
   комментарий в `internal/agent_loop/session.go` про yazio, `README.md`,
   `.env.example`.

## Что нужно, чтобы продолжить

- Либо доступ к Premier / Premier Free с локализацией BY или RU (заявка на
  platform.fatsecret.com; спросить цену региональной базы и `food.create`) —
  тогда полноценный поиск `foods.search` v3+ с `region=BY&language=ru`.
- Либо решение жить на поиске по личным спискам + английском fallback, и
  тогда сначала закрыть вопрос с граммами (см. выше).
