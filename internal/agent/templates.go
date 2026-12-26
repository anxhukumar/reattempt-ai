package agent

import "fmt"

func BuildOpener(s *Shipment, lang string) string {
	item := "your order"
	if len(s.Items) > 0 && s.Items[0].Name != "" {
		item = s.Items[0].Name
	}

	switch lang {
	case "hi":
		switch s.ReasonCode {
		case "ADDRESS_ISSUE":
			return fmt.Sprintf("नमस्ते! आपके %s (%s) की डिलीवरी पते में दिक्कत के कारण नहीं हो सकी। कृपया सही मकान नंबर, लैंडमार्क और पिनकोड साझा करें। (आगे मैसेज न पाने के लिए STOP लिखें)", s.Brand, item)

		case "COD_NOT_READY":
			return fmt.Sprintf("नमस्ते! आपके %s (%s, COD ₹%d) की डिलीवरी पूरी नहीं हो सकी। क्या आप इसे ऑनलाइन प्रीपेड में बदलना चाहेंगे या नई तारीख चुनना चाहेंगे? (आगे मैसेज न पाने के लिए STOP लिखें)", s.Brand, item, s.CODAmount)

		case "CUSTOMER_REFUSED":
			return fmt.Sprintf("नमस्ते! आपके %s (%s) की डिलीवरी स्वीकार नहीं की गई। क्या आप इसे दोबारा डिलीवर करवाना चाहते हैं या रिटर्न (कैंसिल) करना चाहते हैं? (आगे मैसेज न पाने के लिए STOP लिखें)", s.Brand, item)

		default:
			return fmt.Sprintf("नमस्ते! आपके %s (%s) की डिलीवरी आज पूरी नहीं हो सकी। कृपया अगले 3 दिनों में (रविवार छोड़कर) वह तारीख और समय बताएं जब आप दोबारा डिलीवरी चाहते हैं (सुबह, दोपहर या शाम)। (आगे मैसेज न पाने के लिए STOP लिखें)", s.Brand, item)
		}

	case "hinglish":
		switch s.ReasonCode {
		case "ADDRESS_ISSUE":
			return fmt.Sprintf("Hi! Aapke %s (%s) order ki delivery address issue ki wajah se nahi ho paayi. Please sahi house/flat number, landmark aur pincode share kar dein. (Aage messages na paane ke liye STOP likhein)", s.Brand, item)

		case "COD_NOT_READY":
			return fmt.Sprintf("Hi! Aapke %s (%s, COD ₹%d) ki delivery cash ready na hone se miss ho gayi. Kya aap online prepaid link chahenge ya naya delivery slot? (Aage messages na paane ke liye STOP likhein)", s.Brand, item, s.CODAmount)

		case "CUSTOMER_REFUSED":
			return fmt.Sprintf("Hi! Aapke %s (%s) order ki delivery nahi ho paayi. Kya aap re-attempt chahenge ya order return/cancel karwana hai? (Aage messages na paane ke liye STOP likhein)", s.Brand, item)

		default:
			return fmt.Sprintf("Hi! Aapke %s (%s) order ki delivery miss ho gayi. Please agle 3 din mein (Sunday chhodkar) woh date aur time bata dein jab aap dobara delivery chahte hain (morning, afternoon ya evening). (Aage messages na paane ke liye STOP likhein)", s.Brand, item)
		}

	case "ta":
		switch s.ReasonCode {
		case "ADDRESS_ISSUE":
			return fmt.Sprintf("வணக்கம்! உங்கள் %s (%s) ஆர்டரை முகவரியில் உள்ள சிக்கல் காரணமாக டெலிவரி செய்ய முடியவில்லை. தயவுசெய்து சரியான வீட்டு எண், அருகிலுள்ள அடையாள இடம் மற்றும் பின்கோடு ஆகியவற்றைப் பகிரவும். (இனி மெசேஜ்கள் வராமல் இருக்க STOP என அனுப்பவும்)", s.Brand, item)

		case "COD_NOT_READY":
			return fmt.Sprintf("வணக்கம்! உங்கள் %s (%s, COD ₹%d) ஆர்டரை டெலிவரி செய்ய முடியவில்லை. ஆன்லைனில் பணம் செலுத்த விரும்புகிறீர்களா அல்லது வேறு டெலிவரி தேதியைத் தேர்வு செய்ய விரும்புகிறீர்களா? (இனி மெசேஜ்கள் வராமல் இருக்க STOP என அனுப்பவும்)", s.Brand, item, s.CODAmount)

		case "CUSTOMER_REFUSED":
			return fmt.Sprintf("வணக்கம்! உங்கள் %s (%s) ஆர்டரைப் பெற மறுத்ததாகப் பதிவு செய்யப்பட்டுள்ளது. மீண்டும் டெலிவரி செய்ய வேண்டுமா அல்லது ஆர்டரை ரத்து செய்து திருப்பி அனுப்ப வேண்டுமா? (இனி மெசேஜ்கள் வராமல் இருக்க STOP என அனுப்பவும்)", s.Brand, item)

		default:
			return fmt.Sprintf("வணக்கம்! உங்கள் %s (%s) ஆர்டரை இன்று டெலிவரி செய்ய முடியவில்லை. அடுத்த 3 நாட்களில் (ஞாயிற்றுக்கிழமை தவிர) எந்தத் தேதியில், எந்த நேரத்தில் (காலை, மதியம் அல்லது மாலை) மீண்டும் டெலிவரி செய்ய வேண்டும் என்பதைத் தெரிவிக்கவும். (இனி மெசேஜ்கள் வராமல் இருக்க STOP என அனுப்பவும்)", s.Brand, item)
		}

	default:
		switch s.ReasonCode {
		case "ADDRESS_ISSUE":
			return fmt.Sprintf("Hi! Delivery for your %s order (%s) could not be completed due to an address issue. Please share your correct house/flat number, landmark, and pincode. (To stop receiving further messages, reply STOP)", s.Brand, item)

		case "COD_NOT_READY":
			return fmt.Sprintf("Hi! Delivery for your %s order (%s, COD ₹%d) could not be completed as cash wasn't ready. Would you like to switch to online prepaid or choose a new delivery date? (To stop receiving further messages, reply STOP)", s.Brand, item, s.CODAmount)

		case "CUSTOMER_REFUSED":
			return fmt.Sprintf("Hi! Delivery for your %s order (%s) was marked as refused. Would you like to schedule another delivery attempt or cancel and return the order? (To stop receiving further messages, reply STOP)", s.Brand, item)

		default:
			return fmt.Sprintf("Hi! Delivery for your %s order (%s) could not be completed today. Please share a preferred date within the next 3 days (excluding Sunday) and a preferred time slot (morning, afternoon, or evening) for another delivery attempt. (To stop receiving further messages, reply STOP)", s.Brand, item)
		}
	}
}

func OptOutConfirmation(lang string) string {
	switch lang {
	case "hi":
		return "आपका अनुरोध दर्ज कर लिया गया है। अब हम आपको इस डिलीवरी के बारे में कोई और संदेश नहीं भेजेंगे।"
	case "hinglish":
		return "Aapko opt-out kar diya gaya hai. Ab aapko is delivery ke liye koi aur message nahi aayega."
	case "ta":
		return "உங்கள் கோரிக்கை பதிவு செய்யப்பட்டது. இனி இந்த டெலிவரி குறித்து எந்த செய்தியும் அனுப்பப்படாது."
	default:
		return "You have been opted out. We will not send any further messages regarding this delivery."
	}
}

func ReminderMessage(s *Shipment, lang string) string {
	switch lang {
	case "hi":
		return fmt.Sprintf("रिमाइंडर: कृपया अपने %s ऑर्डर के लिए नया डिलीवरी समय या कोई अपडेट साझा करें। (आगे मैसेज न पाने के लिए STOP लिखें)", s.Brand)

	case "hinglish":
		return fmt.Sprintf("Quick reminder: please apne %s order ke liye naya delivery slot ya koi update share kar dein. (Aage messages na paane ke liye STOP likhein)", s.Brand)

	case "ta":
		return fmt.Sprintf("நினைவூட்டல்: உங்கள் %s ஆர்டருக்கான புதிய டெலிவரி நேரம் அல்லது ஏதேனும் புதுப்பிப்பைப் பகிரவும். (இனி மெசேஜ்கள் வராமல் இருக்க STOP என அனுப்பவும்)", s.Brand)

	default:
		return fmt.Sprintf("Quick reminder: please share a new delivery slot or any update for your %s order. (To stop receiving further messages, reply STOP)", s.Brand)
	}
}

func NoPromiseFallback(lang string) string {
	switch lang {
	case "hi":
		return "माफ़ कीजिए, हम डिस्काउंट, रिफंड या मुफ्त डिलीवरी का वादा नहीं कर सकते। आप चाहें तो हम डिलीवरी दोबारा शेड्यूल कर सकते हैं या ऑर्डर रिटर्न कर सकते हैं।"
	case "hinglish":
		return "Sorry, hum discount, refund ya free delivery offer nahi kar sakte. Aap chahein toh hum re-attempt schedule kar sakte hain ya order return kar sakte hain."
	case "ta":
		return "மன்னிக்கவும், தள்ளுபடி, பணம் திரும்பப் பெறுதல் அல்லது இலவச டெலிவரி வழங்க முடியாது. மீண்டும் டெலிவரி செய்யலாம் அல்லது ஆர்டரைத் திருப்பி அனுப்பலாம்."
	default:
		return "I'm unable to offer discounts, refunds, or free delivery. I can help reschedule your delivery or mark the order for return—how would you like to proceed?"
	}
}

// OffTopicFallback returns a short, fixed delivery-only steer-back message.
func OffTopicFallback(lang string) string {
	switch lang {
	case "hi":
		return "मैं केवल आपकी डिलीवरी में मदद कर सकता हूँ। कृपया री-अटेम्प्ट, पता अपडेट या ऑर्डर के बारे में बताएं।"
	case "hinglish":
		return "Main sirf aapki delivery mein madad kar sakta hoon. Kripya re-attempt, address update ya order ke baare mein batayein."
	case "ta":
		return "உங்கள் டெலிவரி தொடர்பான உதவி மட்டுமே வழங்க முடியும். மறு முயற்சி அல்லது முகவரி மாற்றம் குறித்து தெரிவிக்கவும்."
	default:
		return "I can only assist with your delivery. Please let me know if you'd like to reschedule, update your address, or cancel this shipment."
	}
}
