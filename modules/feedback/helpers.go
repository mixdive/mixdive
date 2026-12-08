package feedback

import "go.mongodb.org/mongo-driver/mongo/options"

// returnAfter makes FindOneAndUpdate answer the document as updated.
func returnAfter() *options.FindOneAndUpdateOptions {
	return options.FindOneAndUpdate().SetReturnDocument(options.After)
}
