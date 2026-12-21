# F6-01 升版、混版與回復操作稿

在核准的隔離 Kubernetes 目標演練預建及 init 模式，各使用至少兩個 Gateway Pod，並準備合成上游及相同的基準站台。以下指令由平台人員以明確指定的 context、namespace 與 release 執行。

## 1. 保存基準並凍結設定發布

記錄目前 Helm revision、values、完整映像摘要、外掛與 worker 版本、站台或受管設定指紋及所有目標 Pod。保存已驗證的前版工件與相容的完整設定快照。設定與機密由既有權限及備份機制保護。

```sh
helm --kube-context "$context" -n "$namespace" history "$release"
kubectl --context "$context" -n "$namespace" get pods \
  -l "app.kubernetes.io/name=boxer,app.kubernetes.io/instance=$release" \
  -o custom-columns='POD:.metadata.name,READY:.status.containerStatuses[*].ready,IMAGE:.status.containerStatuses[*].imageID'
```

凍結設定寫入，確認設定指紋及操作者。DB-less 保留舊站台的完整設定或不可變 ConfigMap/Secret 名稱。Traditional 使用唯一授權寫入端，Hybrid 由控制平面管理並核對每個資料平面。準備「候選程式加舊設定」的 `candidate-compatible.yaml`，另保存前版的 Helm revision。

## 2. 換版與查證

```sh
helm --kube-context "$context" -n "$namespace" upgrade "$release" charts/boxer \
  -f candidate-compatible.yaml --wait --timeout 10m
kubectl --context "$context" -n "$namespace" rollout status "deployment/$release" --timeout=10m
```

逐一檢查全部目標 Pod 的映像 ID、外掛與 worker 版本、啟動日誌內的套件摘要及預檢結果。init 模式另查 `install-boxer` 容器日誌。核對 Pod readiness、Service EndpointSlice、設定指紋，並針對每個目標節點執行流量案例。DB-less 與 Traditional 由受保護的 Admin API 查 `GET /schemas/plugins/boxer`；Hybrid 由控制平面查 Schema，逐一查證 DP 實際設定及流量。

所有必要節點一致且相容矩陣通過後，DB-less 再以完整候選站台及相同程式版本進行第二次 rollout。外部模式由唯一授權寫入者依現行發布契約執行設定更新與逐節點查證。任何部分生效或未知狀態都凍結新發布。

## 3. V11 部分失敗演練

在隔離環境保留舊設定，故意將候選 worker 期望版本改為映像未包含的版本，使第一個 surge Pod 初始化或預檢失敗。分別用兩種安裝模式演練。

```sh
helm --kube-context "$context" -n "$namespace" upgrade "$release" charts/boxer \
  -f candidate-compatible.yaml --set-string installation.workerVersion=0.1.0-dev-missing \
  --wait --timeout 2m
kubectl --context "$context" -n "$namespace" rollout status "deployment/$release" --timeout=30s
kubectl --context "$context" -n "$namespace" get pods \
  -l "app.kubernetes.io/instance=$release"
kubectl --context "$context" -n "$namespace" get endpointslices \
  -l "kubernetes.io/service-name=$release"
```

預期升版及 rollout 無法完成。失敗的候選 Pod 無 readiness，舊有相容節點繼續服務，作業停止推進。確認日誌指出缺少的 worker 或不符版本，Service endpoints 排除失敗節點，且原有流量保持基準結果。記錄混版狀態及各節點觀察，持續凍結新設定發布。

## 4. 回復

1. 保持隔離及設定凍結，核對設定指紋與變更歸屬。若已有外部變更，先人工處理競爭及設定差異。
2. 先由唯一設定寫入者還原前版可讀的設定。DB-less 使用保存的完整站台；外部模式由既有管理端／控制平面完成設定回復及查證。需要時在隔離的前版環境先驗證回切。
3. 使用已知良好 Helm revision 回復成對的映像、套件版本、宣告式設定及其他部署值。若前版使用外部 ConfigMap/Secret，確認對應版本的物件仍可取得。

```sh
helm --kube-context "$context" -n "$namespace" rollback "$release" "$known_good_revision" \
  --wait --timeout 10m
kubectl --context "$context" -n "$namespace" rollout status "deployment/$release" --timeout=10m
```

4. 對照所有目標節點的工件摘要、設定指紋、Schema 與 readiness，再逐節點執行 [V11 基準流量](../../docs/composition/distribution/validation.md) 及既有非 Boxer 路由。全部與基準一致才解除隔離與設定凍結。無法查證或仍有部分失敗則保留事件紀錄並持續隔離。

移除前由設定所有者保護聚合入口，撤除所有 Boxer 實例及委派引用，核對其餘外掛與原路由後再移除 Chart 部署。依發行契約保留版本及稽核紀錄。
