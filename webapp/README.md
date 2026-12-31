# Shipyard Web Dashboard

Shows what Shipyard runs on your server: the state of each application, its usage, its alerts and its deployments. It also helps to write a `paas.yaml`.

## Prerequisites

- Node.js 20+
- Shipyard API running (default: http://localhost:8080)

## Getting Started

### 1. Install Dependencies

```bash
npm ci
```

### 2. Configure API URL

Only needed when the API is not on http://localhost:8080. Create a `.env.local` file:

```env
NEXT_PUBLIC_API_URL=http://localhost:8080
```

### 3. Run Development Server

```bash
npm run dev
```

Open [http://localhost:3000](http://localhost:3000) in your browser.

The metrics are collected while `shipyard monitor` runs. Without it, the dashboard says that it has no recent data.

## Pages

| Page | Content |
|------|---------|
| `/` | Totals, the quay (one container per pod), recent deployments and alerts |
| `/apps` | All applications, with a search |
| `/apps/<name>` | Usage over 1 hour, 24 hours or 7 days, health checks, deployments and configuration |
| `/monitoring` | Total usage, alerts to acknowledge or resolve, the applications that use the most |
| `/deploy` | Open, paste or generate a `paas.yaml`, then download it. The dashboard does not deploy by itself |
| `/generator` | A form that writes a `paas.yaml` |

## Code

- `components/Shell.tsx`: the navigation around every page
- `components/common.tsx`: page header, panels, figures, statuses and notices
- `components/ui/`: buttons, fields, table and dialog from [shadcn/ui](https://ui.shadcn.com/)
- `lib/use-live.ts`: loads data, then again every 5 seconds
- `lib/paas.ts`: writes and checks `paas.yaml`
- `app/globals.css`: the colours of both themes. Blue and orange come from the logo, and orange only marks what needs attention

## API Integration

The dashboard connects to the Shipyard API for:

- **GET /api/health** - API health check
- **GET /api/apps** - List applications
- **GET /api/apps/:name** - Application details
- **GET /api/apps/:name/metrics** - Application metrics
- **GET /api/apps/:name/health** - Health checks
- **GET /api/monitoring/summary** - Dashboard summary
- **GET /api/alerts** - Active alerts
- **POST /api/alerts/:id/resolve** - Resolve alert
- **POST /api/alerts/:id/acknowledge** - Acknowledge alert

## Technologies

- **Framework**: [Next.js 15](https://nextjs.org/) with App Router
- **Language**: TypeScript
- **Styling**: [Tailwind CSS](https://tailwindcss.com/)
- **UI Components**: [shadcn/ui](https://ui.shadcn.com/)
- **Icons**: [Lucide React](https://lucide.dev/)
- **Charts**: [Recharts](https://recharts.org/)

## Development

### Run Development Server

```bash
npm run dev
```

### Build for Production

```bash
npm run build
```

### Start Production Server

```bash
npm run start
```

## Environment Variables

| Variable | Description | Default |
|----------|-------------|---------|
| `NEXT_PUBLIC_API_URL` | Shipyard API URL | `http://localhost:8080` |

## Features in Detail

### Updates

The pages ask the API for new data every 5 seconds while their tab is visible. The monitoring page has a button to pause.

### API token

When the API requires a token, the dashboard asks for it and keeps it until the tab is closed. Never put it in a `NEXT_PUBLIC_` variable: every visitor could read it.

### Dark theme

The dashboard follows the theme of the system. The button at the bottom of the navigation changes it, and the browser remembers it.

## Deployment

### Docker

```bash
docker build -t shipyard-webapp --build-arg NEXT_PUBLIC_API_URL=https://api.shipyard.example.com .
docker run -p 127.0.0.1:3000:3000 shipyard-webapp
```

The browser calls the API directly, so `NEXT_PUBLIC_API_URL` is its address as the browser sees it. It is part of the build: another address needs another image. The image published with each release uses `http://localhost:8080`. The API must also accept the origin of the dashboard, see its `-origins` flag in the [API README](../api/README.md).

## Contributing

1. Follow the existing code style
2. Use TypeScript for type safety
3. Follow React best practices
4. Test all features before submitting

## License

Part of the Shipyard project, released under the MIT License with the Commons Clause. See [LICENSE](../LICENSE).
