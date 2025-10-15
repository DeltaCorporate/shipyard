#!/bin/bash

# Script pour démarrer l'API Shipyard avec les logs

API_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$API_DIR"

# Vérifier si l'API est déjà en cours d'exécution
if lsof -Pi :8080 -sTCP:LISTEN -t >/dev/null 2>&1; then
    echo "⚠️  L'API est déjà en cours d'exécution sur le port 8080"
    echo ""
    echo "Pour arrêter l'API:"
    echo "  pkill shipyard-api"
    echo ""
    echo "Pour voir les logs:"
    echo "  tail -f api.log"
    exit 1
fi

# Créer le binaire s'il n'existe pas
if [ ! -f "./shipyard-api" ]; then
    echo "🔨 Building API..."
    go build -o shipyard-api .
fi

echo "🚀 Démarrage de l'API Shipyard..."
echo "📊 Logs: $API_DIR/api.log"
echo ""
echo "Pour arrêter l'API:"
echo "  pkill shipyard-api"
echo ""
echo "Pour voir les logs en temps réel:"
echo "  tail -f $API_DIR/api.log"
echo ""

# Démarrer l'API avec logs
./shipyard-api 2>&1 | tee api.log
