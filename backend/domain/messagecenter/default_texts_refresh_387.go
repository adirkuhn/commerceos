package messagecenter

import "github.com/adirkuhn/commerceos/domain/locale"

// EmailLookRefreshKey is the once-per-shop step that gives the built-in
// customer messages a shop never edited the words of #387: the shop's logo
// and colour in the email layout, and the expected delivery time in "Out
// for delivery" and "Order shipped". A template it edited keeps its words.
const EmailLookRefreshKey = "email-look-delivery-window:2026-12"

// customerEmailsBefore387 are the fingerprints of every built-in customer
// email's words before #387 (testdata/customer_emails_before_387.json):
// the layout before the shop's look, the parcel messages before the
// expected delivery time.
var customerEmailsBefore387 = map[string]map[string]locale.Locale{
	DefaultItemRefunded: {
		"c5168ca5f8a8b1eb6d43296b81c32489aad765a0689d781c13203e2b953b6e01": locale.English,
		"00b9a84bb7c1eb08a2eb90295b8a0560ae8eb480f6110b84beb6b9e60c6d1283": locale.Dutch,
		"55fcbe6925b08a39b5f5d3cbc74e6c026550bbb063a0055b6640a888d19344ec": locale.Portuguese,
	},
	DefaultItemReplaced: {
		"c6e9c9eac08d3f942bb59086fc1f65b49ed4c0e582362e6b5fc0b778e261bd93": locale.English,
		"fe55b34c80c9db25a886b0e841cab0ea873b246ffbfcce26f1b05c3e0c7f8f03": locale.Dutch,
		"b1011b0b044591df9895483844f94d81193ff13489beba6b2fd31ba9a022eb28": locale.Portuguese,
	},
	DefaultItemsRefundedReplaced: {
		"d69128ab22c72e801a5e1841241cb36cd174d3f0295f8afe854d8f4d704ef847": locale.English,
		"2388761b2ac369508f00375c64059296eca481307cc1dc97e1de585352063a40": locale.Dutch,
		"fe91f7f991016fd1ad6f74e77c1190fd97a0d62cac49fe8826bb84ea7b5937f8": locale.Portuguese,
	},
	DefaultOrderConfirmation: {
		"5880c48f3ef9cbde34a39fbb01272f98ccaba9b6d1bbdf54183f2833f1d85823": locale.English,
		"47be9ffe5e5ee5c534b6205aec4a6062845e7cfd3f0ab9765b76a8d3f9b79783": locale.Dutch,
		"dc09c8f42e807370980128e4015561345e3cb32c8daef37b69639b17eb85d8d9": locale.Portuguese,
	},
	DefaultOrderShipped: {
		"27446195d257396ccf744e9adec1ad7eeacb82b880f3bd93f190078b19ce7745": locale.English,
		"8ea9c98d5dd105061a789e9c031f81503ae200f7a86fdd6e83c05a87f52ee1df": locale.Dutch,
		"2cd61fef62982a8f9baf7afd18ec30566f94740c345f6652581c85d46fa6b252": locale.Portuguese,
	},
	DefaultOrderStatus: {
		"6275f70437c12cb6174165c0ea248b9ca965c8cc80b7cac073f50f3a8f774500": locale.English,
		"04f927f213729fd22fd05824c0919c3914225914e9ea06508479eac3ed3e35c8": locale.Dutch,
		"5d2b3ceb368141bfff1a6d0c58298094f0836ff73431bab9d48c613ce8f79dea": locale.Portuguese,
	},
	DefaultRefundIssued: {
		"edfa65cd4b4215fc0c2ea2b17b6f00be22c7ee1b05f035cfa71c4c671698dc46": locale.English,
		"253d9a285c8a7ca73cd9bcc862d06f52dcdf843e9d07bf734f9f84a4618c6544": locale.Dutch,
		"932f528eb1563b0726da503e0de771f9afe2e1307fd8c50f4be8f6b9be6b2b0e": locale.Portuguese,
	},
	DefaultRefundReview: {
		"0de685ebfbb458ea5fd2bb1aecc5a40237ed201de675439d4d48c6b70176d998": locale.English,
		"0ccaf18245ef8fece6482ead48a13822d6e49ac655b68d7609399a4233745ef4": locale.Dutch,
		"af53f9d2a81389f0e0414537eadc3d1a525d5db1cba177e0b7de8b60e5673e99": locale.Portuguese,
	},
	DefaultShipmentDelivered: {
		"5f571bd83c84fee628c35f1085d87a33802d723877f671d03b64a88c4761cb9a": locale.English,
		"ef683d4ae10a166934610575a59f2a21a05be99d285916a7a47fa73d08dd4564": locale.Dutch,
		"f3db7c09ce1c3c4507ab392c3d61501b6b70705b6e02cb122f8b4760ef7801fc": locale.Portuguese,
	},
	DefaultShipmentLabelCreated: {
		"a8a1784d92ac2dd446068982bd56e65fe57d79598940a9d1a92948cfab692d5a": locale.English,
		"cb6a6094027ec82200989b5dd77b445daac75f263525118c8779626ecc75c083": locale.Dutch,
		"7da7befa0360cffff1b5083cc17b7c8cec04c145ac169c53984de2cb8b456141": locale.Portuguese,
	},
	DefaultShipmentOutForDelivery: {
		"593bb9472f06c2ad55adc0a1be9a91b47623cc790556f318dcbd8a1b870c1904": locale.English,
		"0e2603afb9cd269f7e24a47d0e7522755806e387dc8c1545395b1e171655c2bd": locale.Dutch,
		"a42718d6b7e29adf59969b5cd19d7742f307961f5ff4be06d9d28edc34ccc51a": locale.Portuguese,
	},
	DefaultShipmentPickupReady: {
		"a6b0a6b28bbf24d3db8f5ca66639a0c731a7c8096c5d7e436c796186dc0c6d25": locale.English,
		"de1a36e6178cb6a48dddef59dd8fcf61a73f2f89002bf546e8b60a7337826608": locale.Dutch,
		"5f2ab9c7cb220d53f13474a3823a8b3e9c4cf7892734e8cd99d715903cbff44f": locale.Portuguese,
	},
	DefaultShipmentProblem: {
		"eb19ea7a0801715650dad004c92b19b2eb8eb1f13d0cabe421b1f3132ae176d1": locale.English,
		"7e0b79ea9860e987162d6c39de033a98546ef564dbb77838005d0787634f65a5": locale.Dutch,
		"c7cff18d80077fc9e08fdadbeed8e42b65e8ee6069e7c1bbc5318c1a78b30ece": locale.Portuguese,
	},
}
