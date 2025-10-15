#!/bin/bash

# Script pour arrêter l'API Shipyard

echo "🛑 Arrêt de l'API Shipyard..."

if pkill -9 shipyard-api 2>/dev/null; then
    echo "✅ API arrêtée avec succès"
else
    echo "ℹ️  Aucune API en cours d'exécution"
fi
