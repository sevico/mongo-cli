package main

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func findDocuments(ctx context.Context, collection *mongo.Collection, out output, filter bson.D, opts *options.FindOptionsBuilder) error {
	cursor, err := collection.Find(ctx, filter, opts)
	if err != nil {
		return err
	}
	return out.cursor(ctx, cursor)
}

func aggregateDocuments(ctx context.Context, collection *mongo.Collection, out output, pipeline mongo.Pipeline) error {
	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		return err
	}
	return out.cursor(ctx, cursor)
}

func insertDocument(ctx context.Context, collection *mongo.Collection, out output, doc bson.D) error {
	result, err := collection.InsertOne(ctx, doc)
	if err != nil {
		return err
	}
	return out.document(bson.D{{Key: "acknowledged", Value: result.Acknowledged}, {Key: "insertedId", Value: result.InsertedID}})
}

func updateDocument(ctx context.Context, collection *mongo.Collection, out output, filter bson.D, update any, opts ...options.Lister[options.UpdateOneOptions]) error {
	result, err := collection.UpdateOne(ctx, filter, update, opts...)
	if err != nil {
		return err
	}
	return out.updateResult(result)
}

func (out output) updateResult(result *mongo.UpdateResult) error {
	doc := bson.D{{Key: "acknowledged", Value: result.Acknowledged}}
	if result.Acknowledged {
		doc = append(doc, bson.E{Key: "matchedCount", Value: result.MatchedCount}, bson.E{Key: "modifiedCount", Value: result.ModifiedCount})
		if result.UpsertedCount > 0 {
			doc = append(doc, bson.E{Key: "upsertedCount", Value: result.UpsertedCount}, bson.E{Key: "upsertedId", Value: result.UpsertedID})
		}
	}
	return out.document(doc)
}

func deleteDocument(ctx context.Context, collection *mongo.Collection, out output, filter bson.D) error {
	result, err := collection.DeleteOne(ctx, filter)
	if err != nil {
		return err
	}
	doc := bson.D{{Key: "acknowledged", Value: result.Acknowledged}}
	if result.Acknowledged {
		doc = append(doc, bson.E{Key: "deletedCount", Value: result.DeletedCount})
	}
	return out.document(doc)
}
