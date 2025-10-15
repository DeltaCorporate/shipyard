#!/bin/bash

# Script pour voir les logs de l'API en temps réel

API_DIR="$(cd "$(dirname "$0")" && pwd)"

if [ -f "$API_DIR/api.log" ]; then
    echo "📋 Logs de l'API Shipyard (Ctrl+C pour quitter)"
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo ""
    tail -f "$API_DIR/api.log"
else
    echo "⚠️  Aucun fichier de log trouvé"
    echo "Démarrez l'API avec: ./start-api.sh"
fi
