# Shipyard Web Dashboard

Modern web interface for managing Kubernetes applications deployed via Shipyard PaaS.

## Features

- 📊 **Real-time Dashboard** - Live metrics and application status
- 🚀 **Application Management** - View and monitor applications
- 🔄 **Live Data** - Refreshed every 5 seconds
- 🔔 **Alerts** - Active alerts management and notifications
- 📱 **Responsive Design** - Works on desktop and mobile
- 🎨 **Modern UI** - Built with Next.js, Tailwind CSS, and shadcn/ui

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

## Pages

### Dashboard (`/`)
- Overview of all applications
- Real-time statistics
- Recent applications and alerts
- Quick action buttons

### Applications (`/apps`)
- List all deployed applications
- Search and filter
- Status monitoring
- Navigate to details

### Application Details (`/apps/[name]`)
- Detailed application information
- Real-time metrics (CPU, memory, pods)
- Health check status
- Configuration details
- Environment variables and domains

### Monitoring (`/monitoring`)
- Real-time monitoring dashboard
- New data every 5 seconds
- Cluster resource usage
- Active alerts management
- All applications status

### Deploy (`/deploy`)
- Upload, paste or generate a paas.yaml
- Example configurations
- Download it and deploy with `shipyard deploy`: the dashboard does not deploy by itself

## Project Structure

```
webapp/
├── app/
│   ├── page.tsx              # Dashboard home
│   ├── layout.tsx            # Root layout
│   ├── apps/
│   │   ├── page.tsx          # Applications list
│   │   └── [name]/
│   │       └── page.tsx      # Application details
│   ├── monitoring/
│   │   └── page.tsx          # Monitoring dashboard
│   └── deploy/
│       └── page.tsx          # Deploy interface
├── components/
│   └── ui/                   # UI components (shadcn/ui)
├── lib/
│   ├── api.ts               # API client
│   ├── types.ts             # TypeScript types
│   └── utils.ts             # Utility functions
└── public/                   # Static assets
```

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

### Real-time Updates

The monitoring page asks the API for new data every 5 seconds. The "Live" button stops it.

### API token

When the API requires a token, the dashboard asks for it and keeps it until the tab is closed. Never put it in a `NEXT_PUBLIC_` variable: every visitor could read it.

### Responsive Design

All pages are fully responsive and work on:
- Desktop (1920px+)
- Laptop (1280px+)
- Tablet (768px+)
- Mobile (375px+)

### Dark Mode

The UI supports dark mode through Tailwind CSS classes.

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
