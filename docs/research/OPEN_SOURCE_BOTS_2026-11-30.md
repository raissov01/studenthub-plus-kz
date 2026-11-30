# SIVA: ашық бот жобаларын салыстыру — 2026-11-30

Пайдаланушы талабы: бот толық автоматты жұмыс істейді. Операторға беру болмайды. Диалогты нақтылау пайдаланушының өзімен жүргізіледі; уақытша ақау шектеулі қайталанады; дайын нәтиже тексеріліп қана жіберіледі.

Бұл зерттеу transport, диалог күйі және орындалу сенімділігін бөлек бағалады. Төмендегі commit-тер GitHub-тың нақты tree дерегінен алынды. Идеялар SIVA-ның Go кодына бейімделді; жаңа Node/Python/Ruby runtime қосылған жоқ.

| Жоба | Тексерілген код | Лицензия мәтіні/метадерегі | Пайдалы механизм | SIVA шешімі |
|---|---|---|---|---|
| BuilderBot | [packages/bot/src/context/stateClass.ts](https://github.com/codigoencasa/builderbot/blob/5626e593678898c4cb9bcdcf4bb687b9544ea347/packages/bot/src/context/stateClass.ts) · `5626e5936788` | MIT | Әр жіберушінің күйі, параметрді үстінен жаңарту; per-chat кезек пен тоқтату сигналдары. | Қолданылды: квиздің тілі, саны, материалы бөлек сақталады. SIVA-ның бұрынғы per-chat transport кезегі сақталды. |
| Rasa SDK | [rasa_sdk/forms.py](https://github.com/RasaHQ/rasa-sdk/blob/48445502eb7b18b105c2d4c6e357dccd2b597664/rasa_sdk/forms.py) · `48445502eb7b` | Apache-2.0 | Жетіспейтін slot-ты сұрау, енгізілген slot-тарды тексеру және толықтыру. | Қолданылды: тақырып/сан жетіспесе нақтылау; параграф/фото бойынша санды өзі тағайындамау. |
| LangGraph | [libs/langgraph/langgraph/pregel/_retry.py](https://github.com/langchain-ai/langgraph/blob/3e3dbd42c5329dd404669ccd923c005c814bee3a/libs/langgraph/langgraph/pregel/_retry.py) · `3e3dbd42c532` | MIT | Шектеулі қайталау, timeout, checkpoint арқылы жалғастыру; қайталанатын side effect-ті бөлу. | Жаңа мазмұн тексерісіне шектеулі retry/timeout қосылды. Durable checkpoint әлі енгізілген жоқ. |
| Chatwoot | [app/models/conversation.rb](https://github.com/chatwoot/chatwoot/blob/b0d70aa345480cf0794245c187e87cc8e50bb7de/app/models/conversation.rb) · `b0d70aa34548` | MIT, enterprise бөлігі бөлек | Conversation status, оқиғалар және орындалмаған диалогтың көрінуі. | Мәртебе мен орындалмаған сұраныс есебінің үлгісі пайдалы. Пайдаланушы талабы: оператор болмайды; human handoff енгізілмейді. |
| whatsmeow | [retry.go](https://github.com/tulir/whatsmeow/blob/f669d7f55764df4aa99d7fa06eb01fb802ceffe2/retry.go) · `f669d7f55764` | MPL-2.0 | WhatsApp протоколы, retry receipt, pairing/session. | Қазір қолданылып тұр. Сессияны сақтап, нақты membership қатесін уақытша желі қатесінен бөлу тексерілді. |
| Baileys | [src/Utils/message-retry-manager.ts](https://github.com/WhiskeySockets/Baileys/blob/bb0a87e0326ca8f882fe716c7ee42da362f73fc0/src/Utils/message-retry-manager.ts) · `bb0a87e0326c` | MIT | Шектеулі retry counters, жіберілген хабар кэші, message ID бойынша қайталау. | Тұрақты message ID мен dedup үлгісін салыстырдым. SIVA transport-ты ауыстыру қажет емес. |
| WAHA | [src/modules/waha-webhook/WebhookPlugin.sender.ts](https://github.com/devlikeapro/waha/blob/c42f68ab25b93fd77f583e17477cbcc9d14471cc/src/modules/waha-webhook/WebhookPlugin.sender.ts) · `c42f68ab25b9` | Apache-2.0 | Typed webhook оқиғалары, webhook delivery және қайта жеткізу конфигурациясы. | SIVA-ның internal API/outbox/ack шекаралары осы тәсілмен салыстырылды. Бөлек сервис орнатылған жоқ. |
| Evolution API | [src/api/integrations/event/webhook/webhook.controller.ts](https://github.com/evolution-foundation/evolution-api/blob/182c255ae351ff31043d7d6b872799b809338c42/src/api/integrations/event/webhook/webhook.controller.ts) · `182c255ae351` | Apache-2.0 негізі, қосымша шарттары бар | Webhook event routing, интеграция session-дары және бірнеше жеткізу арнасы. | Session/event келісімшарты пайдалы. Код тікелей көшірілген жоқ; қолданыстағы Go қызметі кеңейтілді. |

## Нақты алынған тәсілдер

- Квиз ниеті мәтіннен бөлек құрылымда сақталады: тақырып, материал, сан, тіл. Кейінгі «на русском» саны мен материалын жоғалтпайды.
- Required slot жоқ болса бір қысқа нақтылау: тақырып немесе сан. «Тогда уменьши» дегеннен 5 сұрақ ойдан тағайындалмайды.
- Бір хабарламадағы source + сұраныс бірге өңделеді. Құрал нәтижесін бот қайтадан еркін мәтінмен бұрмаламайды.
- Дайын нәтиженің саны сұралған санмен сәйкес болмаса, жартысын «дайын» деп бермейді.
- Сыртқы мазмұн тексерісі timeout және ең көбі бір retry қолданады; өтпеген мәтін дауыс провайдеріне жіберілмейді.

## SIVA-да бұрыннан бар, сақталған механизмдер

Transport әр чатты бір worker кезегіне бекітеді. Outbox/ack тұрақты delivery ID қолданады. Үзілген желі нақты топтан шығарылу болып саналмайды. Жеке деректер typed, авторизацияланған backend жолдарымен беріледі. Бұлар жаңа кітапхана орнатылды деген сөз емес.

## Келесі инженерлік басымдықтар

1. Ұзақ квиз үшін durable job/checkpoint: queued/running/retrying/completed/failed, crash-тен кейін жалғастыру және тек бір рет жеткізу.
2. Квиз контексті мен уақытша сілтемелерді restart-тен тәуелсіз сақтау. Қазіргі RAM TTL шектеулері негізгі аудитте көрсетілген.
3. Орындалмаған сұранысты автоматты қайта жоспарлау; операторға кезек жоқ. Қайтымсыз өтінішті қайталау кезінде idempotency мен пайдаланушы растауы сақталуы тиіс.
4. Typed action trace: дербес мәтін/телефон/кілтсіз count/lang/source-kind/нәтиже және қате коды.

## Шекара

Толық Chatwoot/WAHA/Evolution платформасы орнатылған жоқ. Күй сақтау, валидация, retry және оқиға үлгілері салыстырылып, қажет бөлігі қолданыстағы қызметке бейімделді. Chatwoot-тың enterprise каталогы және Evolution-ның қосымша лицензия шарттары жеке мәтіндерде көрсетілген; мұнда олар plain MIT/Apache деп берілмейді.
