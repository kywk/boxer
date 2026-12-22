# Compose an API in the low-code editor

[繁體中文](editor.md) · [Start the editor](quickstart.en.md#start-the-editor) · [Documentation](../README.en.md)

The screenshots show the standalone editor with Traditional Chinese controls. You can run the entire customer example in your browser with synthetic data.

## Load the example

1. Enter a project name and select **開啟或建立** (open or create).
2. Select **匯入 YAML** and load [composition.yaml](../composition/examples/composition.yaml) first. Importing a flow resets the environment and tests.
3. Open **環境與測資** (environment and fixtures). Import [Environment](../composition/examples/environment.yaml) and [TestSuite](../composition/examples/tests.yaml) with their respective buttons. Close the dialog with **關閉**.
4. Choose **Flow**, then **全圖** (fit graph). Select `compose` on the canvas or in the node selector.

![Two HTTP nodes feed the highlighted jq node. The inspector shows customer.body and policies.body.](../images/flow.png)

Both calls read `request.path.id`. For C001, the customer call fetches `/customers/C001` and the policy call fetches `/customers/C001/policies`. Check the two mappings in the right panel. To reconnect a field, drag from an output port to its input port.

| Source | Destination | Value available there |
|---|---|---|
| `customer.body` | `compose` → `customer` | `.customer.name` is Alice |
| `policies.body` | `compose` → `policies` | `.policies.items` contains P001 and P002 |
| `compose` | `result` → `body` | One JSON object returned with status 200 |

## Make a change the test will catch

Select `compose` and click **定位 YAML** (locate in YAML). In **Split**, edit the jq field on the right. Change `select(.active == true)` to `select(.active == false)` and click **套用 jq** (apply jq). Check the updated YAML in the middle. Unapplied edits are discarded when you leave the node.

![Split view showing the false filter in the source alongside the graph and the jq field](../images/split.png)

Click **Run TestSuite**. If a mock is pinned, unpin it and rerun. The response still has status 200, but the filter now selects P002. The `active-only` assertion reports `expect.response mismatch`. Close the dialog, click **復原** (undo) to restore `true`, and rerun.

![The offline test returns Alice, P001 and HTTP 200 with one passing case](../images/suite.png)

Look for `P001` and **整套驗證通過** (suite passed). The demo timeline plays synthetic events independently of the WASM test runner.

## Save and reproduce the result

Use **匯出 YAML** to download the flow. Export Environment and TestSuite separately from **環境與測資**. Run the [CLI checks](quickstart.en.md#validate-and-test) against those three files. The browser retains the flow draft for the same origin, directory and project. Refreshing, importing a flow or switching projects resets the in-memory environment and tests. Keep secrets out of local drafts.

## Choose a branch

In another project, import [flow-control.yaml](../../contracts/composition/testdata/targets/flow-control.yaml). Select `choose`, then **自動布局** (auto layout) and **全圖**. The applied predicate `.code == 200` selects `selectPolicy` or an empty array. Use **定位 YAML** to inspect the saved expression. The If builder on the right prepares a new condition.

![A switch and an If / Else node feed a chain of merge operations](../images/branch.png)

Use **＋ 流程控制** to add If / Else, Switch or Merge. Connect the selected output to downstream nodes. Connecting every candidate directly to Merge can trigger every call. See [execution rules](../architecture/composition.en.md).

## Other entry points

- In the [local OSS lab](../../lab/oss/README.md) (Chinese), open the customer-overview plugin from Manager, then **全螢幕開啟 Editor**. Change `result` from 200 to 201, preview the diff, confirm the instance save and query C001 on the demo page. Restore 200 afterward. This changes lab traffic. Avoid the native Manager Save button.
- The [managed editor](../architecture/management-api.en.md) opens in a new tab. It supports existing jq programs and response status codes on registered aggregates. Saving a draft and deploying are separate actions.
- For Gateway IR v1.0 JSON, use the [separate prototype](../../frontend/README.md) (Chinese). Its **Import IR** dialog takes JSON.

![Gateway IR prototype showing the VIP condition and mock test panel](../images/gateway-ir.png)
