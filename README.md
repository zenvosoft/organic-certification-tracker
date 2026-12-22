# Organic Certification Tracker

Keeps the proof behind organic goods for farms, traders and processors: the certificates of suppliers, the history of every field, what was brought onto it, and the way of each lot from the field or the supplier to the customer. Goods without proof are blocked, and the mass balance shows what came in and what went out under which claim.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run
through its pages, forms and API with test data, and by unit tests of the conversion rules, the certificates and one chain from the field to a sale.
It has not been used in production: try it with your own fields first. No authority or control body has reviewed it.

## Features

- **Certificates** of your own company, farms and suppliers, with the products they name. They count only after a second person has compared them with the register. Scans can be attached as PDF, PNG or JPEG.
- **Fields** with area, neighbours, buffer strip and the evidence for the begin of conversion. The page shows from which day annual and perennial crops are organic.
- **Standards:** conversion times are records that you edit. Two examples, for the EU and the USA, can be loaded.
- **Inputs** as allowed, only with permission, or prohibited, with the list in which you found them. A prohibited input or treated seed starts the conversion of the field again and blocks what was harvested since.
- **Nitrogen from manure** per hectare and year, with a warning above your limit.
- **Harvest lots** get their claim from the field record. A harvest above the plausible yield is blocked.
- **Receiving:** the claim on the delivery note is compared with the certificates of the supplier on that day. Missing or reused transaction certificates block the lot.
- **Processing** with the organic share of the ingredients, which decides whether the product may be called organic.
- **Sales** only from stock, only with a claim that the lot has and that your own certificate names.
- **Trace** of every lot in both directions. When a lot loses its claim, everything made from it follows, and the customers to inform are listed until you record how they were told.
- **Mass balance** per product and claim, and yields per crop.
- **Inspections** of farms with deviations, corrections and their confirmation.
- CSV export of every list, import of fields, and a JSON API.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or newer.

    go run .

Open http://127.0.0.1:8095 and enter the setup code printed in the terminal.

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `127.0.0.1:8095` | listen address |
| `DATA_DIR` | `data` | data folder; one running copy per folder. Scans are in its folder `files` |
| `TLS_CERT`, `TLS_KEY` | none | serve HTTPS |
| `COOKIE_SECURE` | none | set to `true` behind an HTTPS proxy |

## Set up

1. Under Standards, load the examples or enter your own, and compare every number with the present text of the law.
2. Under Rules, check the nitrogen limit, the organic share and the time between inspections.
3. Add crops and products, with the highest plausible yield for each crop.
4. Add your own company, your farms and your suppliers. Enter their certificates and the products named in them. A second person verifies them.
5. Add or import the fields, and record the crops that stand on them.
6. Add the inputs you use and those that are a risk, such as sprays of a neighbour.

At least two users are needed, because by default nobody confirms their own work.

## Rules and formulas

- Conversion counts from its begin, or from the last prohibited input or treated seed after that.
- An annual crop is organic when the conversion time was over at sowing or, if the standard says so, at harvest. A perennial crop is organic when the time for perennial crops was over at harvest.
- A harvest is "in conversion" when the months for this claim are over, and otherwise not organic. If the certificate of the farm names the crop with a lower claim, the lower one counts.
- A certificate counts on a day when it is verified, the day lies between its first and last day (both included), and it was not withdrawn on or before that day.
- Nitrogen per hectare = quantity × nitrogen content ÷ 100 ÷ area of the field. The sum of a calendar year is compared with the limit for each field. The EU limit is a mean over the land of the farm, so this check is the stricter one.
- Organic share = organic kg ÷ all agricultural ingredients in kg × 100. Leave out added water and salt. Goods in conversion count as not organic in this share. A product keeps the claim "in conversion" only when all its ingredients are in conversion and of one single product.
- Closing stock = opening + bought + harvested + made − used − sold − lost. Lots stand under their present claim.
- Yield of processing = made ÷ ingredients × 100.

The values in the examples and rules are starting points. Sources to check: Regulation (EU) 2018/848 with its Annex II and Implementing Regulation (EU) 2021/1165 for permitted inputs, and 7 CFR Part 205 for the USA. Private labels often ask for more.

## Import

CSV with comma or semicolon, a header line and columns in any order. `name`, `start`, `proof` and `buffer` are optional:

    farm,field,name,area,standard,start,proof,buffer
    F1,N1,Long acre,10,EU,2023-03-01,Contract with the control body,6

Farm and standard must exist. Known fields are skipped. If one row is wrong, nothing is imported.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Overview | `/dashboard` | Viewer |
| Farms and suppliers | `/operators` | Viewer |
| Certificates | `/certificates` | Viewer |
| Fields | `/fields` | Viewer |
| Crops and yields | `/yields` | Viewer |
| Lots | `/lots` | Viewer |
| Sales | `/sales` | Viewer |
| Mass balance | `/balance` | Viewer |
| Inspections | `/inspections` | Viewer |
| Crops and products | `/products` | Viewer |
| Inputs | `/inputs` | Viewer |
| Standards | `/standards` | Viewer |
| Rules | `/settings` | Organic manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
|---|---|
| Viewer | see, print and export everything |
| Farm, purchasing and production | also add farms, suppliers, products and fields, enter certificates, record inputs, sowing, harvest, receiving, processing, sales, inspections and corrections |
| Organic manager | also verify and withdraw certificates, release and downgrade lots, confirm corrections, edit master data, inputs, standards and rules |
| Administrator | also manage users and API tokens |

## API

Create a token under API tokens and send it as a bearer token.

    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8095/api/v1/proof?supplier=SUG1&product=SUG"
    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8095/api/v1/fields?farm=F1"
    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8095/api/v1/lots?lot=W1"
    curl -H "Authorization: Bearer TOKEN" -d '{"supplier":"SUG1","product":"SUG","lot":"S-3","quantity_kg":500,"claim":"organic","transaction_certificate":"COI.PY.2026.2"}' http://127.0.0.1:8095/api/v1/lots
    curl -H "Authorization: Bearer TOKEN" -d '{"farm":"F1","field":"N1","input":"CMP","day":"2026-03-31","quantity":9000,"reason":"Spring"}' http://127.0.0.1:8095/api/v1/inputs-used

`proof` tells a purchasing system whether a supplier may deliver a product today, and with which claim. Claims are `organic`, `conversion` and `conventional`. A received lot gives 201, also when it is `blocked`. A broken rule gives 422 with the reason in `error`.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/proof` | Viewer |
| GET | `/api/v1/fields` | Viewer |
| GET | `/api/v1/lots` | Viewer |
| POST | `/api/v1/lots` | Farm, purchasing and production |
| POST | `/api/v1/inputs-used` | Farm, purchasing and production |
<!-- /endpoints -->

## Limits

- It certifies nothing and does not make you compliant. The decision about land, goods and labels belongs to your control body.
- Certificates are not looked up online. There is no connection to TRACES, to the Organic Integrity Database or to other registers: a person checks and writes down how.
- Animals, wild collection, aquaculture and wine rules are not covered, and neither are crop rotation plans, laboratory results and maps.
- Other parts of a field can have another history. Split such a field into two records.
- When your own certificate is withdrawn, new sales with a claim are refused, but sales made before are not listed for a recall.
- All quantities of goods are in kg. Nothing is sent by email.
- The download of the backup contains the records. Copy the folder `files` in the data folder as well, it holds the scans.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
