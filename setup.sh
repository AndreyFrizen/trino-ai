#!/usr/bin/env bash

set -e

CLUSTER=trino-ai
NS=trino-ai
RELEASE=trino-ai

kind create cluster --name $CLUSTER
kubectl config use-context kind-$CLUSTER

kubectl create namespace $NS

helm repo add trino https://trinodb.github.io/charts/
helm repo update

helm install $RELEASE trino/trino -n $NS -f trino-values.yaml
kubectl get pods -n $NS -w

kubectl port-forward -n $NS svc/$RELEASE-trino 8080:8080

(cd go-app && go run .) & echo "AI UI:    http://localhost:8081"
